// Package chat implements the simple chat exchange: one serialized send
// per conversation that appends the user message, drives a bounded
// completion with the built-in tools against the selected provider
// model, persists every row (intent-before-execution), and emits
// durable-first timeline events. SendStream streams volatile deltas
// (reasoning/content) on the same exchange; Send is that exchange
// without deltas. No agents — the base
// exchange the engine layer later generalizes.
package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// DefaultSessionID is the eternal quick-chat conversation's fixed
// identity: the ONE chat-type session (the session model).
const DefaultSessionID = "default"

// ErrUnknownSession names a send against a session id that does not
// exist (and is not the default, which is created on first use).
var ErrUnknownSession = errors.New("chat: unknown session")

// ErrSessionBusy names a send into a research session whose engine run
// is still live (serialize per session: extend it with continue
// instead). The server maps this to 409 session_busy.
var ErrSessionBusy = errors.New("chat: session busy — a research run is live")

// MaxToolRounds bounds tool execution per send. Raised 2→6 with the
// ward+MCP tool plane (operator direction): enter-ward → shell → read
// chains need room; still a LEAN bound (the engine pipeline is the
// deep one).
const MaxToolRounds = 6

// HistoryBound bounds the provider context window (rows).
const HistoryBound = 200

// Delta is one streamed chat fragment (volatile — never persisted).
type Delta struct {
	Kind string // "reasoning" | "content"
	Text string
}

// StreamingCompleter is the optional streaming seam: providers.ChatClient
// implements it; SendStream requires it.
type StreamingCompleter interface {
	ChatCompletionStream(ctx context.Context, p providers.Provider, model, token string, messages []providers.ChatMessage, tools []providers.ChatToolDef, onDelta func(providers.ChatStreamDelta)) (providers.ChatResponse, error)
}

// Completer is the seam over the providers chat client (tests inject
// scripted completions).
type Completer interface {
	ChatCompletion(ctx context.Context, p providers.Provider, model, token string, messages []providers.ChatMessage, toolDefs []providers.ChatToolDef) (providers.ChatResponse, error)
}

// CredentialResolver resolves a provider's request credential.
type CredentialResolver func(ctx context.Context, p providers.Provider) (string, error)

var idCounter uint64

// Service runs the chat exchange.
type Service struct {
	persona func() (string, error) // composed static system prompt (nil = none)
	// extraTools mounts additional tool planes (the ward plane — the
	// chat is the research surface; nil = none).
	extraTools         func() []domain.Tool
	extraToolsForModel func(string, providers.Provider, string) []domain.Tool
	modelPolicy        func(string, providers.Provider, string) error
	// activeWard renders the ## Active Ward section when the session
	// hosts a ward (nil = never).
	activeWard func() string
	// recall injects remembered facts as a ## Context system message
	// (alaya fused recall; nil = no memory in the lean exchange).
	recall func(ctx context.Context, text string) []string
	// researchPath routes research-SESSION exchanges through the
	// engine (the wrapped RunGoal path) in the named session. Nil =
	// research falls back to the lean exchange (wiring incomplete —
	// tests).
	researchPath func(ctx context.Context, sessionID, text, providerName, model string) SendOutcome

	store     *store.Store
	provider  func(name string) (providers.Provider, error)
	resolve   CredentialResolver
	completer Completer
	toolProv  domain.Provider
	caps      *domain.CapabilityRegistry // the planes' capabilities (15); nil renders from tool defs
	bus       *eventbus.Bus

	sendMu     sync.Mutex // serializes whole exchanges (never holds a db tx over a provider call)
	clearEpoch atomic.Uint64
	// busyMu/busy guard research sessions: one live engine run each.
	busyMu        sync.Mutex
	busy          map[string]bool
	vaultDeleting bool
	clearWard     func(string)

	idGen func() string
}

// New wires the chat service. idGen is injectable for deterministic ids.
// The provider+credential are resolved atomically when provStore is set.
func New(st *store.Store, providerLookup func(string) (providers.Provider, error), resolve CredentialResolver, completer Completer, toolProv domain.Provider, bus *eventbus.Bus, idGen func() string) *Service {
	if idGen == nil {
		idGen = func() string {
			return fmt.Sprintf("msg-%d-%06d", time.Now().UnixNano(), atomic.AddUint64(&idCounter, 1))
		}
	}
	return &Service{store: st, provider: providerLookup, resolve: resolve, completer: completer, toolProv: toolProv, bus: bus, idGen: idGen}
}

// SendOutcome is a send's result: the appended rows on success, or the
// typed failure with the persisted user row and cursor.
type SendOutcome struct {
	Rows      []store.Message
	EndCursor int64
	Err       error // typed providers failure or chat error
}

// runExchange is the one LEAN exchange implementation shared by SendIn
// and SendStreamIn (no drift between the paths; both are pinned by
// tests). The caller already resolved sess (a chat-type session —
// research sessions route to the engine before this runs).
func (s *Service) runExchange(ctx context.Context, sess *store.Session, text, providerName, model string, epoch uint64, stream streamCompleteFn, onBoundary func()) SendOutcome {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.clearEpoch.Load() != epoch {
		return SendOutcome{Err: fmt.Errorf("chat: session was cleared before the exchange began")}
	}
	sessionID := sess.ID
	root, err := s.store.EnsureSession(sessionID, sess.Type)
	if err != nil {
		return SendOutcome{Err: err}
	}
	// EnsureSession reopened the root row as 'running' BEFORE anything ran.
	// Until the model call completes and the exchange finishes the row,
	// every early return owns closing it — or it reads as a live run
	// forever (roster "working", deletion refused). finishRun-style
	// terminal writes win: AbandonExecution leaves a closed row alone.
	abandon := func(err error) {
		reason := "interrupted: the exchange ended before the model replied"
		if err != nil {
			reason = "interrupted: " + err.Error()
		}
		_ = s.store.AbandonExecution(root, reason) //nolint:errcheck // best effort; the boot sweep and the roster reconcile are the backstops
	}

	// 1. Persist the user message before any network call.
	user, err := s.store.Append(store.Message{ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "user", Content: text})
	if err != nil {
		abandon(err)
		return SendOutcome{Err: err}
	}
	s.emitEvent(user, root, "")
	outcome := SendOutcome{Rows: []store.Message{user}}
	fail := func(err error) SendOutcome {
		outcome.Err = err
		outcome.EndCursor = user.Seq
		abandon(err)
		return outcome
	}

	p, err := s.provider(providerName)
	if err != nil {
		return fail(err)
	}
	if s.modelPolicy != nil {
		if err := s.modelPolicy(sessionID, p, model); err != nil {
			return fail(err)
		}
	}
	token, err := s.resolve(ctx, p)
	if err != nil {
		return fail(err)
	}

	// 2. Compaction-aware, exchange-complete history window.
	hw, err := s.store.HistoryWindow(sessionID, "", HistoryBound)
	if err != nil {
		return fail(err)
	}
	// The roster first (15): the tools this exchange offers decide what
	// the prompt may tell the model — the roster section is rendered from
	// the same list the model gets, so the two cannot disagree. (14: the
	// persona promised memory_remember while this roster withheld it.)
	toolProv := s.toolProv
	if s.extraTools != nil {
		if extra := s.extraTools(); len(extra) > 0 {
			toolProv = domain.Multi(s.toolProv, staticProvider{extra})
		}
	}
	if s.extraToolsForModel != nil {
		if extra := s.extraToolsForModel(sessionID, p, model); len(extra) > 0 {
			toolProv = domain.Multi(toolProv, staticProvider{extra})
		}
	}
	toolDefs := toolChatDefs(toolProv)
	persona := ""
	if s.persona != nil {
		c, err := s.persona()
		if err != nil {
			err = fmt.Errorf("chat: composed prompt: %w", err) // never run on a broken/empty persona
			abandon(err)
			return SendOutcome{Err: err}
		}
		persona = c
		// Fill the composer's marker with the roster of exactly the tools
		// offered (a prompt composed without the marker is left alone).
		persona = domain.WithRoster(persona, toolProv.Tools(), s.caps.For(domain.PlaneChat))
	}
	if s.activeWard != nil {
		if section := s.activeWard(); section != "" {
			persona = strings.TrimSpace(persona + "\n\n" + section)
		}
	}
	messages := windowToChatMessages(hw)
	if persona != "" {
		// Persona first: identity precedes any compaction summary.
		messages = append([]providers.ChatMessage{{Role: "system", Content: persona}}, messages...)
	}
	if s.recall != nil {
		// Memory recall: the lean exchange still knows what the user
		// told it before (the session type gates the pipeline, never
		// the knowledge).
		if hits := s.recall(ctx, text); len(hits) > 0 {
			var b strings.Builder
			b.WriteString("## Context\n\nRemembered facts relevant to this message:\n")
			for _, h := range hits {
				b.WriteString("- " + h + "\n")
			}
			messages = append([]providers.ChatMessage{{Role: "system", Content: b.String()}}, messages...)
		}
	}
	var usage providers.ChatUsage

	complete := func(ctx context.Context, messages []providers.ChatMessage, offered []providers.ChatToolDef) (providers.ChatResponse, error) {
		if stream != nil {
			res, err := stream(ctx, p, token, messages, offered)
			// Exchange boundary: flush volatile deltas BEFORE the durable
			// completion event publishes and sendMu releases, so observers
			// never see typing after completion (nor stale fragments
			// interleaved into the next send).
			if onBoundary != nil {
				onBoundary()
			}
			return res, err
		}
		return s.completer.ChatCompletion(ctx, p, model, token, messages, offered)
	}

	// 3. Bounded tool rounds.
	for round := 0; round <= MaxToolRounds; round++ {
		offerTools := round < MaxToolRounds // final round: no tools, force an answer
		offered := toolDefs
		if !offerTools {
			offered = nil
		}
		res, err := complete(ctx, messages, offered)
		if err != nil {
			return fail(err)
		}
		usage.PromptTokens += res.Usage.PromptTokens
		usage.CompletionTokens += res.Usage.CompletionTokens

		if len(res.Message.ToolCalls) == 0 || res.FinishReason != "tool_calls" {
			// Final answer row (provenance + request usage + reasoning).
			assistant, err := s.store.Append(store.Message{
				ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "assistant",
				Content: res.Message.Content, Reasoning: res.Message.Reasoning,
				Provider: providerName, Model: model,
				PromptTokens: nullInt(usage.PromptTokens), CompletionTokens: nullInt(usage.CompletionTokens),
			})
			if err != nil {
				return fail(err)
			}
			s.emitEvent(assistant, root, "")
			outcome.Rows = append(outcome.Rows, assistant)
			outcome.EndCursor = assistant.Seq
			return outcome
		}

		// Persist the assistant tool-call INTENT before executing.
		intentJSON, _ := json.Marshal(res.Message.ToolCalls)
		intent, err := s.store.Append(store.Message{
			ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "assistant",
			Content: res.Message.Content, Reasoning: res.Message.Reasoning,
			ToolCalls: string(intentJSON),
			Provider:  providerName, Model: model,
		})
		if err != nil {
			return fail(err)
		}
		s.emitEvent(intent, root, "")
		outcome.Rows = append(outcome.Rows, intent)
		messages = append(messages, chatToProvider(res.Message))

		// Execute each requested tool; persist result rows.
		for _, call := range res.Message.ToolCalls {
			result := domain.Execute(ctx, toolProv, call.Function.Name, call.Function.Arguments)
			s.emitToolEvent(sessionID, root, call.Function.Name, result)
			content := result.Output
			if result.Err != nil {
				content = "error: " + result.Err.Error() // model-visible failure
			}
			toolRow, err := s.store.Append(store.Message{
				ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "tool",
				Content: content, ToolCallID: call.ID, ToolName: call.Function.Name,
			})
			if err != nil {
				return fail(err)
			}
			s.emitEvent(toolRow, root, call.Function.Name)
			outcome.Rows = append(outcome.Rows, toolRow)
			messages = append(messages, providers.ChatMessage{Role: "tool", Content: content, ToolCallID: call.ID, Name: call.Function.Name})
		}
	}
	// Unreachable: the final round offers no tools, so the loop always
	// returns inside it; keep a typed guard anyway.
	return fail(fmt.Errorf("chat: tool rounds exhausted"))
}

// windowToChatMessages maps a HistoryWindow to provider messages; the
// summary becomes a system message.
func windowToChatMessages(hw store.HistoryWindow) []providers.ChatMessage {
	var out []providers.ChatMessage
	if hw.Summary != nil {
		out = append(out, providers.ChatMessage{Role: "system", Content: hw.Summary.Content})
	}
	for _, m := range hw.Rows {
		cm := providers.ChatMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID, Name: m.ToolName}
		if m.ToolCalls != "" {
			_ = json.Unmarshal([]byte(m.ToolCalls), &cm.ToolCalls)
		}
		out = append(out, cm)
	}
	return out
}

func chatToProvider(m providers.ChatMessage) providers.ChatMessage { return m }

// toolChatDefs maps the provider's tools to OpenAI defs.
func toolChatDefs(p domain.Provider) []providers.ChatToolDef {
	var defs []providers.ChatToolDef
	for _, tool := range p.Tools() {
		d := tool.Def()
		var params any
		_ = json.Unmarshal([]byte(d.ParamsJSON), &params)
		def := providers.ChatToolDef{Type: "function"}
		def.Function.Name = d.Name
		def.Function.Description = d.Description
		def.Function.Parameters = params
		defs = append(defs, def)
	}
	return defs
}

// emitEvent persists a session timeline event BEFORE volatile publish.
// emitEvent persists a session timeline event and (F-15, pinned by
// characterization tests) publishes ONLY on successful persistence — the
// OPPOSITE of the engine adapter's emit, which publishes despite append
// failure. Bus publish errors (e.g. ErrClosed on a closed bus) are
// swallowed; durability is never lost. Policy follow-up:
// backend-engine-run-ownership.
func (s *Service) emitEvent(m store.Message, execID, toolName string) {
	kind := "session"
	payload := map[string]any{"role": m.Role, "content": m.Content, "message_id": m.ID, "seq": m.Seq}
	if toolName != "" {
		payload["tool"] = toolName
	}
	payloadJSON, _ := json.Marshal(payload)
	evt := store.Event{ID: s.idGen(), SessionID: m.SessionID, ExecutionID: execID, Kind: kind, Payload: string(payloadJSON)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		// The stored identity rides the live frame (web-replay-parity): an
		// empty id would defeat every client's repeat-by-id dedupe.
		_ = s.bus.Publish(context.Background(), domain.TimelineEvent{ID: evt.ID, SessionID: m.SessionID, ExecutionID: execID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.TimelineEventKind(kind), Text: m.Content}) // ctx-ok: F-15 fire-and-forget emit
	}
}

// emitToolEvent is emitEvent for tool-call events (same F-15 semantics).
func (s *Service) emitToolEvent(sessionID, execID, name string, result domain.Result) {
	payload, _ := json.Marshal(map[string]any{"tool": name, "output": result.Output, "error": errString(result.Err)})
	evt := store.Event{ID: s.idGen(), SessionID: sessionID, ExecutionID: execID, Kind: "tool_call", Payload: string(payload)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		_ = s.bus.Publish(context.Background(), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, ExecutionID: execID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventToolCall, Text: name}) // ctx-ok: F-15 fire-and-forget emit
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func nullInt(v int64) sqlNull { return sqlNull{Valid: v > 0, Int64: v} }

type sqlNull = sql.NullInt64

// ProviderStore is the subset of the providers Store the chat needs
// (atomic provider+credential resolution — the same seam discovery uses).
type ProviderStore interface {
	Lookup(name string) (providers.Provider, error)
	ResolvedLookup(ctx context.Context, name string) (providers.Provider, string, error)
	Secrets() providers.SecretStore
}

// NewStoreBacked wires the chat over the providers store's atomic
// lookup+credential seam, avoiding the update-race where a provider's
// new key could be sent to its old URL.
func NewStoreBacked(db *store.Store, provStore ProviderStore, completer Completer, toolProv domain.Provider, bus *eventbus.Bus, idGen func() string) *Service {
	svc := New(db,
		provStore.Lookup,
		func(ctx context.Context, p providers.Provider) (string, error) {
			return providers.ResolveCredential(ctx, p, provStore.Secrets())
		},
		completer, toolProv, bus, idGen)
	return svc
}
