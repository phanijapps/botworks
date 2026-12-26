package einohand

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"time"
	"unicode/utf8"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// Durable-first (design D6, constitution rule 4): every event is appended
// to the store BEFORE it is published on the bus or sent on the run's
// channel; every row is the store's own shape so the Timeline Tree and the
// UI read einohand runs like any other engine's.
const (
	maxVisibleOutput = 48 << 10 // what the model reads of one result (plan.md §4)
	maxEventError    = 16 << 10 // the contract's error field (openapi.yaml)
	maxToolName      = 256      // the contract's tool field
)

// runScope is one run's identity: where its rows and events belong, and
// where a failed durable write is remembered (a lost row is never silent:
// the run is marked failed with the count — constitution rule 4).
type runScope struct {
	sessionID string
	execID    string
	agent     string
	events    chan domain.TimelineEvent
	losses    *lossLog
}

// lossLog is thread-safe: Steer's caller and the driver both write to it.
type lossLog struct {
	mu   sync.Mutex
	errs []string
}

func (l *lossLog) add(what string, err error) {
	if l == nil || err == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errs = append(l.errs, what+": "+err.Error())
}

func (l *lossLog) first() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.errs) == 0 {
		return ""
	}
	return l.errs[0]
}

func (l *lossLog) count() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.errs)
}

var idCounter int64

func nextID() int64 { return atomicAdd(&idCounter) }

func newEventID() string { return fmt.Sprintf("evt-%d-%d", time.Now().UnixNano(), nextID()) }

func newRowID(prefix string) string {
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixNano(), nextID())
}

// emit appends, publishes and streams one event of a kind without a payload.
func (e *Engine) emit(ctx context.Context, rc runScope, kind domain.TimelineEventKind, text string) {
	e.emitEvent(ctx, rc, kind, text, nil, nil)
}

// emitEvent is the one path every frame takes: append (durable), publish
// (bus), stream (channel) — in that order.
func (e *Engine) emitEvent(ctx context.Context, rc runScope, kind domain.TimelineEventKind, text string,
	evt *domain.TimelineEvent, payload map[string]any) {
	if evt == nil {
		evt = &domain.TimelineEvent{Kind: kind}
	}
	evt.ID, evt.SessionID, evt.ExecutionID, evt.Agent, evt.Kind = newEventID(), rc.sessionID, rc.execID, rc.agent, kind
	if evt.Text == "" {
		evt.Text = text
	}
	evt.Timestamp = time.Now().UTC()
	if payload == nil {
		payload = map[string]any{"text": evt.Text, "agent": rc.agent}
	}
	raw, _ := json.Marshal(payload)
	if e.deps.Store != nil {
		rc.losses.add("append "+string(kind), e.appendEvent(store.Event{ID: evt.ID, SessionID: rc.sessionID, ExecutionID: rc.execID, Kind: string(kind), Payload: string(raw)}))
	}
	rc.losses.add("publish "+string(kind), e.publish(context.WithoutCancel(ctx), *evt)) // ctx-ok: fire-and-forget after the durable append
	if rc.events == nil {
		return
	}
	select {
	case rc.events <- *evt:
	case <-ctx.Done():
	}
}

// emitToolCall publishes one tool attempt — success, refusal or failure —
// under the INNER name (never the wire name), with bounded visible output,
// the refusal code or error as the frame's error, and never the raw
// arguments (design D5/D6). The text is the name, as the first engine's
// frames read (the UI shows it as the tool).
func (e *Engine) emitToolCall(ctx context.Context, rc runScope, res toolResult) {
	tc := &domain.ToolCallPayload{Tool: res.inner, Output: res.output, DurationMS: time.Since(res.started).Milliseconds()}
	if res.err != "" {
		tc.Error = res.err
	}
	evt := &domain.TimelineEvent{Kind: domain.EventToolCall, ToolCall: tc}
	e.emitEvent(ctx, rc, domain.EventToolCall, res.inner, evt, map[string]any{"text": res.inner, "agent": rc.agent, "tool": tc})
}

// emitHookDecision publishes a hook's decision in the first engine's text
// format ("hook pre_tool_use <name>: block — reason") so the UI reads it.
func (e *Engine) emitHookDecision(ctx context.Context, rc runScope, ev domain.HookEvent, d domain.HookDecision) {
	subject := ev.ToolName
	text := fmt.Sprintf("hook %s", ev.Event)
	if subject != "" {
		text += " " + subject
	}
	text += ": " + string(d.Action)
	if d.Reason != "" {
		text += " — " + d.Reason
	}
	evt := &domain.TimelineEvent{Kind: domain.EventHookDecision, Hook: &d}
	e.emitEvent(ctx, rc, domain.EventHookDecision, text, evt, map[string]any{"text": text, "agent": rc.agent, "hook": d, "event": ev.Event})
}

func (e *Engine) appendAssistant(rc runScope, content, toolCallsJSON string, provider, modelID string, u *schemaUsage) (store.Message, error) {
	m := store.Message{
		ID: newRowID("msg-assistant"), SessionID: rc.sessionID, ExecutionID: rc.execID, Role: "assistant", Agent: rc.agent,
		Content: content, ToolCalls: toolCallsJSON, Provider: provider, Model: modelID,
	}
	if u != nil {
		m.PromptTokens, m.CompletionTokens = sql.NullInt64{Int64: u.prompt, Valid: true}, sql.NullInt64{Int64: u.completion, Valid: true}
	}
	return e.deps.Store.Append(m)
}

func (e *Engine) appendToolRow(rc runScope, callID, inner, content string) (store.Message, error) {
	return e.deps.Store.Append(store.Message{
		ID: newRowID("msg-tool"), SessionID: rc.sessionID, ExecutionID: rc.execID, Role: "tool", Agent: rc.agent,
		ToolCallID: callID, ToolName: inner, Content: content,
	})
}

func (e *Engine) appendUserRow(rc runScope, content string) (store.Message, error) {
	return e.deps.Store.Append(store.Message{
		ID: newRowID("msg-user"), SessionID: rc.sessionID, ExecutionID: rc.execID, Role: "user", Agent: rc.agent, Content: content,
	})
}

// boundOutput truncates in the middle, keeping the head and the tail and
// saying how much was removed (plan.md §4: 48 KiB for mediated results).
func boundOutput(s string) string {
	const limit = maxVisibleOutput
	if len(s) <= limit {
		return s
	}
	head, tail := limit/2, limit/2
	start := len(s) - tail
	for start < len(s) && !utf8.RuneStart(s[start]) { // the tail begins on a rune
		start++
	}
	removed := start - runeStart(s, head)
	return s[:runeStart(s, head)] + fmt.Sprintf("\n…[%d bytes truncated]…\n", removed) + s[start:]
}

// boundTo keeps the head of a text (names, errors, reasons) and says so.
func boundTo(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	max = runeStart(s, max)
	return s[:max] + fmt.Sprintf("…[%d bytes truncated]", len(s)-max)
}

// runeStart backs i up to a rune boundary in s, so a bound never splits
// a character.
func runeStart(s string, i int) int {
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}
