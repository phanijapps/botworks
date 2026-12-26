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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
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
	// contextPolicy clears a request's junk before each round of a send (39);
	// nil = none. inputBudget names the model's input ceiling in tokens.
	contextPolicy ContextPolicy
	inputBudget   func(provider, model string) int
	// composer renders the quick-chat system prompt from its kind for
	// one message (the recall rides in as the kind's context section, 27);
	// nil = no system prompt.
	composer func(ctx context.Context, text string) (string, error)
	// extraTools mounts additional tool planes (the ward plane — the
	// chat is the research surface; nil = none).
	extraTools         func() []domain.Tool
	extraToolsForModel func(string, providers.Provider, string) ([]domain.Tool, ExchangeCard)
	modelPolicy        func(string, providers.Provider, string) error
	// activeWard renders the ## Active Ward section when the session
	// hosts a ward (nil = never).
	activeWard func() string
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
	release, ok := s.sessionLease(ctx, sessionID)
	if !ok {
		return SendOutcome{Err: fmt.Errorf("%w: %s", ErrSessionBusy, sessionID)}
	}
	defer release()
	// The session could have been deleted while this send waited for sendMu.
	if _, err := s.resolveSession(sessionID); err != nil {
		return SendOutcome{Err: err}
	}
	if previous := s.attachmentOutcome(ctx, sessionID); previous != nil {
		return *previous
	}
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
	user, err := s.store.AppendAttachmentMessage(ctx, store.Message{ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "user", Content: text}, store.AttachmentSendFrom(ctx), "")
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
	// The tools this exchange offers are the model's own definitions (the
	// prompt's roster section went with it — 30/31).
	toolProv := s.toolProv
	if s.extraTools != nil {
		if extra := s.extraTools(); len(extra) > 0 {
			toolProv = domain.Multi(s.toolProv, staticProvider{extra})
		}
	}
	var card ExchangeCard
	if s.extraToolsForModel != nil {
		extra, exchangeCard := s.extraToolsForModel(sessionID, p, model)
		for _, tool := range extra {
			if copies, ok := tool.(interface{ CloseAttachments() }); ok {
				defer copies.CloseAttachments()
			}
		}
		card = exchangeCard
		if len(extra) > 0 {
			toolProv = domain.Multi(toolProv, staticProvider{extra})
		}
	}
	toolDefs := toolChatDefs(toolProv)
	prompt := ""
	if s.composer != nil {
		c, err := s.composer(ctx, text)
		if err != nil {
			err = fmt.Errorf("chat: composed prompt: %w", err) // never run on a broken/empty kind
			abandon(err)
			return SendOutcome{Err: err}
		}
		prompt = c
		if strings.TrimSpace(prompt) == "" {
			err := fmt.Errorf("chat: composed prompt: the kind rendered nothing (config/prompts/kinds/quick_chat.yaml)")
			abandon(err)
			return SendOutcome{Err: err}
		}
	}
	if s.activeWard != nil {
		if section := s.activeWard(); section != "" {
			prompt = strings.TrimSpace(prompt + "\n\n" + section)
		}
	}
	if card != nil {
		prompt = strings.TrimSpace(prompt + "\n\n" + card.Instructions())
	}
	messages := windowToChatMessages(hw)
	for i := range messages {
		if !providers.ReplayMatchesBinding(messages[i].Replay, p, model) {
			messages[i].Replay = nil
		}
	}
	if prompt != "" {
		// The prompt first: identity precedes any compaction summary.
		messages = append([]providers.ChatMessage{{Role: "system", Content: prompt}}, messages...)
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

	// 3. Bounded tool rounds. The final round offers no tools and carries
	// the note; a tool call there — whatever its finish reason — is
	// neither executed nor stored (an intent without a result would break
	// replay). The retry's request alone shows the model its call refused;
	// one more call after that ends with the text or the spent answer (29).
	told := false
	var dropped *providers.ChatMessage
	for round := 0; ; round++ {
		staged := card != nil && card.Ready()
		final := staged || round >= MaxToolRounds
		offered := toolDefs
		if final {
			offered = nil
		}
		// junk cleared before every round's request (39) — the same policy the engine applies
		messages = s.clearContext(ctx, sessionID, root, p.Name, model, messages, offered)
		request := messages
		if final {
			note := finalRoundNote
			if staged {
				note = stagedCardNote
			}
			request = withNote(slices.Clone(messages), note)
			if dropped != nil {
				request = append(request, *dropped)
				for _, call := range dropped.ToolCalls {
					request = append(request, providers.ChatMessage{Role: "tool", Content: noToolNow, ToolCallID: call.ID, Name: call.Function.Name})
				}
			}
		}
		s.emitContextEstimate(ctx, sessionID, root, p.Name, model, request, offered)
		res, err := complete(ctx, request, offered)
		if err != nil {
			return fail(err)
		}
		usage.PromptTokens += res.Usage.PromptTokens
		usage.CompletionTokens += res.Usage.CompletionTokens

		if staged {
			if err := ctx.Err(); err != nil {
				return fail(err)
			}
			res.Message = redactCardIntent(res.Message, card)
			return s.answerRow(ctx, sessionID, root, providerName, model, res, usage, &outcome, fail, card)
		}
		stray := final && len(res.Message.ToolCalls) > 0
		if !stray && (len(res.Message.ToolCalls) == 0 || res.FinishReason != "tool_calls") {
			// Final answer row (provenance + request usage + reasoning).
			return s.answerRow(ctx, sessionID, root, providerName, model, res, usage, &outcome, fail, nil)
		}
		if final {
			if told {
				// the note changed nothing: text, if any, is the answer
				res.Message = redactCardIntent(res.Message, card)
				if strings.TrimSpace(res.Message.Content) == "" {
					res = providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: roundsSpentAnswer}, FinishReason: "stop"}
				}
				return s.answerRow(ctx, sessionID, root, providerName, model, res, usage, &outcome, fail, nil)
			}
			told = true
			m := redactCardIntent(res.Message, card)
			dropped = &m
			continue
		}

		// Persist the assistant tool-call INTENT before executing.
		history := redactCardIntent(res.Message, card)
		intentJSON, _ := json.Marshal(history.ToolCalls)
		intent, err := s.store.Append(store.Message{
			ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "assistant",
			Content: history.Content, Reasoning: history.Reasoning,
			ToolCalls: string(intentJSON), ResponseReplay: providers.EncodeReplay(history.Replay),
			Provider: providerName, Model: model,
		})
		if err != nil {
			return fail(err)
		}
		s.emitEvent(intent, root, "")
		outcome.Rows = append(outcome.Rows, intent)
		messages = append(messages, history)

		// Execute each requested tool; persist result rows.
		for _, call := range res.Message.ToolCalls {
			result := domain.Execute(domain.WithRunScope(ctx, domain.RunScope{SessionID: sessionID, ExecutionID: root, Agent: "root"}), toolProv, call.Function.Name, call.Function.Arguments)
			// a facade tool (einohand's bash) names the capability it ran
			ranAs := call.Function.Name
			if result.ExecutedAs != "" {
				ranAs = result.ExecutedAs
			}
			s.emitToolEvent(sessionID, root, ranAs, result)
			content := result.Output
			if result.Err != nil {
				content = "error: " + result.Err.Error() // model-visible failure
			}
			toolRow, err := s.store.Append(store.Message{
				ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "tool",
				Content: content, ToolCallID: call.ID, ToolName: ranAs,
			})
			if err != nil {
				return fail(err)
			}
			s.emitEvent(toolRow, root, ranAs)
			outcome.Rows = append(outcome.Rows, toolRow)
			messages = append(messages, providers.ChatMessage{Role: "tool", Content: content, ToolCallID: call.ID, Name: call.Function.Name})
		}
	}
}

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
	// emitToolEvent persists and publishes canonical `tool_call` frames
	// (live + replay parity with contracts/openapi.yaml).
	tc := &domain.ToolCallPayload{Tool: name, Output: result.Output, Error: errString(result.Err)}
	payload, _ := json.Marshal(map[string]any{"text": name, "agent": "root", "tool_call": tc})
	evt := store.Event{ID: s.idGen(), SessionID: sessionID, ExecutionID: execID, Kind: "tool_call", Payload: string(payload)}
	if err := s.store.AppendEvent(evt); err == nil && s.bus != nil {
		_ = s.bus.Publish(context.Background(), domain.TimelineEvent{ID: evt.ID, SessionID: sessionID, ExecutionID: execID, Agent: "root", Timestamp: time.Now().UTC(), Kind: domain.EventToolCall, Text: name, ToolCall: tc}) // ctx-ok: F-15 fire-and-forget emit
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
