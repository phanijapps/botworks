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
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/skills"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
	"zbot/zh/progress"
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
	// composer renders the quick-chat kind for one message: the system
	// message, the same bytes on every send, and the recall that rides the
	// turn (27, S0); nil = no system prompt.
	composer    func(ctx context.Context, text string) (ComposedPrompt, error)
	skillPicker SkillPicker  // admits a picked skill before anything is stored (S2a); nil = no picks
	skillOffer  SkillOfferer // the offer for a message, decided before the row is stored (U1, U2); nil = none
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
func (s *Service) runExchange(ctx context.Context, sess *store.Session, text, providerName, model string, epoch uint64, stream streamCompleteFn, onBoundary func(), pick *skills.PreparedPick) SendOutcome {
	ledger := turnLedger{started: time.Now()}
	wait := domain.StartPhase(ctx, domain.LockWait)
	s.sendMu.Lock()
	wait.End(nil)
	defer s.sendMu.Unlock()
	if err := ctx.Err(); err != nil {
		return SendOutcome{Err: err}
	}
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
	resolution := domain.StartPhase(ctx, domain.SessionResolution)
	_, err := s.resolveSession(sessionID)
	resolution.End(err)
	if err != nil {
		return SendOutcome{Err: err}
	}
	if previous := s.attachmentOutcome(ctx, sessionID); previous != nil {
		return *previous
	}
	// A picked send builds its request before anything is stored (S2a): the
	// turn is reserved an id and set in the window in memory, the pick rides
	// it, and only a request that fits is committed. A refusal here leaves
	// no row, no run and no step behind.
	var pre *preparedRequest
	pendingID := ""
	if pick != nil {
		pendingID = s.idGen()
		history := domain.StartPhase(ctx, domain.History)
		hw, err := s.store.ContinuityWindow(ctx, sessionID, "", 0, HistoryBound)
		history.End(err)
		if err != nil {
			return SendOutcome{Err: err}
		}
		hw.Rows = append(hw.Rows, store.Message{ID: pendingID, SessionID: sessionID, Role: "user", Content: text})
		pre, err = s.prepareRequest(ctx, sessionID, text, providerName, model, hw, pendingID, pickTurn(pick, text))
		if err != nil {
			return SendOutcome{Err: err}
		}
		if pre.closeAttachments != nil {
			defer pre.closeAttachments()
		}
		if err := s.checkPickHeadroom(pre, pick); err != nil {
			return SendOutcome{Err: err}
		}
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

	// What the person's row remembers is known before the row is written
	// (U1): a pick (S2a), and — on an ordinary send — the offer, decided here
	// and carried to the composer on the context, so a live Log sees it on
	// the row as it lands. A picked send is never offered anything.
	var offered []skills.Suggestion
	offerTier := 0
	if pick == nil && s.skillOffer != nil {
		ranking := domain.StartPhase(ctx, domain.SkillRanking)
		offered, offerTier = s.skillOffer(ctx, text)
		ranking.End(ctx.Err())
		ctx = withOffer(ctx, offered, offerTier)
	}
	if err := ctx.Err(); err != nil {
		abandon(err)
		return SendOutcome{Err: err}
	}
	// 1. Persist the user message before the model is called (a picked send
	// under the id it reserved), remembering what the turn started with.
	rowID := pendingID
	if rowID == "" {
		rowID = s.idGen()
	}
	save := domain.StartPhase(ctx, domain.Persistence)
	user, err := s.store.AppendAttachmentMessage(ctx, store.Message{ID: rowID, SessionID: sessionID, ExecutionID: root, Role: "user", Content: text, Skills: rememberedSkills(pick, offered, offerTier)}, store.AttachmentSendFrom(ctx), "")
	save.End(err)
	if err != nil {
		abandon(err)
		return SendOutcome{Err: err}
	}
	s.emitEvent(user, root, "")
	outcome := SendOutcome{Rows: []store.Message{user}}
	fail := func(err error) SendOutcome {
		outcome.Err = err
		outcome.EndCursor = outcome.Rows[len(outcome.Rows)-1].Seq
		if ledger.requests > 0 {
			status := "interrupted"
			if errors.Is(err, ErrIncomplete) {
				status = "partial"
			}
			if errors.Is(err, context.Canceled) {
				status = "cancelled"
			}
			if finishErr := s.store.FinishChatFailure(context.WithoutCancel(ctx), sessionID, root, status, err.Error(), ledger.snapshot()); finishErr == nil {
				return outcome
			} else {
				outcome.Err = errors.Join(err, finishErr)
			}
		}
		abandon(err)
		return outcome
	}

	if pre == nil { // an ordinary send: the request is built over the stored row
		history := domain.StartPhase(ctx, domain.History)
		hw, err := s.store.ContinuityWindow(ctx, sessionID, "", 0, HistoryBound)
		history.End(err)
		if err != nil {
			return fail(err)
		}
		pre, err = s.prepareRequest(ctx, sessionID, text, providerName, model, hw, user.ID, ordinaryTurn)
		if err != nil {
			return fail(err)
		}
		if pre.closeAttachments != nil {
			defer pre.closeAttachments()
		}
	}
	if pick != nil {
		s.emitPickStep(ctx, sessionID, root, user.ID, pick)
	} else if len(offered) > 0 {
		s.emitOfferStep(ctx, sessionID, root, user.ID, offered, offerTier)
	}
	p, token, toolProv, toolDefs, card, messages := pre.p, pre.token, pre.toolProv, pre.toolDefs, pre.card, pre.messages
	ledger.bounded = pre.recallBudget && pick == nil

	complete := func(ctx context.Context, messages []providers.ChatMessage, offered []providers.ChatToolDef) (providers.ChatResponse, error) {
		if stream != nil {
			return stream(ctx, p, token, messages, offered)
		}
		return s.completer.ChatCompletion(ctx, p, model, token, messages, offered)
	}

	// One allowance per exchange (S2a): the pick draws on it first, and the
	// loader reads it from the context in place of its own count.
	exchange := skills.NewAllowance()

	if pick != nil {
		if err := exchange.Charge(len(pick.Body)); err != nil { // a fresh allowance: unreachable, and still answered
			return SendOutcome{Err: &SkillRefusal{Reason: "skill_pick: " + pick.Name + ": " + err.Error()}}
		}
	}
	// 3. Bounded tool rounds. The final round offers no tools and carries
	// the note; a tool call there — whatever its finish reason — is
	// neither executed nor stored (an intent without a result would break
	// replay). The retry's request alone shows the model its call refused;
	// one more call after that ends with the text or the spent answer (29).
	told := false
	var dropped *providers.ChatMessage
	var loop progress.Loop
	var decision progress.Decision
	for round := 0; ; round++ {
		staged := card != nil && card.Ready()
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if decision.Stop && !staged {
			s.emitStep(ctx, sessionID, root, decision.Note)
			if err := s.store.FinishChatFailure(context.WithoutCancel(ctx), sessionID, root, "failed", decision.Note, ledger.snapshot()); err != nil {
				return fail(err)
			}
			outcome.Err = errors.New(decision.Note)
			outcome.EndCursor = outcome.Rows[len(outcome.Rows)-1].Seq
			return outcome
		}
		if !staged && ledger.mustSynthesize(messages, pre.toolBytes) {
			ledger.synthesis = true
			s.emitStep(ctx, sessionID, root, budgetNote)
		}
		final := staged || ledger.synthesis || round >= MaxToolRounds
		offered := toolDefs
		toolBytes := pre.toolBytes
		if final {
			offered = nil
			toolBytes = 0
		}
		request := messages
		if decision.Note != "" && !final {
			s.emitStep(ctx, sessionID, root, decision.Note)
			request = withNote(slices.Clone(messages), decision.Note)
		}
		if final {
			note := finalRoundNote
			if ledger.synthesis {
				note = budgetNote
			}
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
		request, bytes, err := s.prepareRound(ctx, sessionID, root, p.Name, model, request, toolBytes, pick == nil || round > 0)
		if err != nil {
			return fail(err)
		}
		if !final && decision.Note == "" {
			// Excerpts are freshly authorized on each request. Only permanent stubs
			// carry forward in the exchange's in-memory history.
			for i := range messages {
				if strings.HasPrefix(request[i].Content, compaction.ClearedPrefix) {
					messages[i] = request[i]
				}
			}
		}
		estimate := compaction.EstimateTokens(bytes)
		if ledger.bounded && ledger.requests > 0 && ledger.spent+int64(estimate+answerReserve) > recallLimit {
			if !ledger.synthesis {
				s.emitStep(ctx, sessionID, root, budgetNote)
			}
			return fail(ErrIncomplete)
		}
		s.emitContextEstimate(ctx, sessionID, root, p.Name, model, bytes)
		roundCtx := domain.NextRound(ctx, told)
		domain.TurnFrom(roundCtx).First(domain.FirstDispatch)
		provider := domain.StartPhase(roundCtx, domain.ProviderCall)
		res, err := complete(roundCtx, request, offered)
		observed := ledger.record(res, estimate, final, told)
		provider.EndProvider(err, bytes, estimate, observed)
		// Flush volatile deltas before any durable completion or lock release.
		if onBoundary != nil {
			delivery := domain.StartPhase(roundCtx, domain.Delivery)
			onBoundary()
			delivery.End(nil)
		}
		if err != nil {
			return fail(err)
		}
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
		if ledger.incomplete(res) {
			return fail(ErrIncomplete)
		}

		if staged {
			res.Message = redactCardIntent(res.Message, card)
			return s.answerRow(roundCtx, sessionID, root, providerName, model, res, &ledger, &outcome, fail, card)
		}
		stray := final && len(res.Message.ToolCalls) > 0
		if !stray && (len(res.Message.ToolCalls) == 0 || res.FinishReason != "tool_calls") {
			// Final answer row (provenance + request usage + reasoning).
			return s.answerRow(roundCtx, sessionID, root, providerName, model, res, &ledger, &outcome, fail, nil)
		}
		if final {
			if told {
				// the note changed nothing: text, if any, is the answer
				res.Message = redactCardIntent(res.Message, card)
				if strings.TrimSpace(res.Message.Content) == "" {
					res = providers.ChatResponse{Message: providers.ChatMessage{Role: "assistant", Content: roundsSpentAnswer}, FinishReason: "stop"}
				}
				return s.answerRow(roundCtx, sessionID, root, providerName, model, res, &ledger, &outcome, fail, nil)
			}
			told = true
			m := redactCardIntent(res.Message, card)
			dropped = &m
			continue
		}

		if ledger.stopExpansion(bytes, res.Message) {
			ledger.synthesis = true
			s.emitStep(ctx, sessionID, root, budgetNote)
			continue
		}
		// Persist the assistant tool-call INTENT before executing.
		history := redactCardIntent(res.Message, card)
		intentJSON, _ := json.Marshal(history.ToolCalls)
		save := domain.StartPhase(roundCtx, domain.Persistence)
		intent, err := s.store.Append(store.Message{
			ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "assistant",
			Content: history.Content, Reasoning: history.Reasoning,
			ToolCalls: string(intentJSON), ResponseReplay: providers.EncodeReplay(history.Replay),
			Provider: providerName, Model: model,
		})
		save.End(err)
		if err != nil {
			return fail(err)
		}
		s.emitEvent(intent, root, "")
		outcome.Rows = append(outcome.Rows, intent)
		messages = append(messages, history)

		// Execute each requested tool; persist result rows.
		var batch progress.Round
		calls := res.Message.ToolCalls
		prep := domain.StartPhase(roundCtx, domain.ToolPreparation)
		toolCtx := s.toolContext(skills.WithAllowance(roundCtx, exchange), sessionID, root, p.Name, model, bytes)
		prep.End(nil)
		err = domain.RunToolBatch(toolCtx, len(calls), func(i int) func(context.Context) domain.Result {
			return prepareRead(toolProv, calls[i])
		}, func(ctx context.Context, i int) domain.Result {
			return executeTool(ctx, toolProv, calls[i])
		}, func(toolCtx context.Context, i int, result domain.Result) error {
			ledger.tools++
			call := calls[i]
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
			save := domain.StartPhase(toolCtx, domain.Persistence)
			toolRow, err := s.store.Append(store.Message{
				ID: s.idGen(), SessionID: sessionID, ExecutionID: root, Role: "tool",
				Content: content, ToolCallID: call.ID, ToolName: ranAs,
			})
			save.End(err)
			if err != nil {
				return err
			}
			s.emitEvent(toolRow, root, ranAs)
			outcome.Rows = append(outcome.Rows, toolRow)
			messages = append(messages, providers.ChatMessage{Role: "tool", Content: content, ToolCallID: call.ID, Name: call.Function.Name, Capability: ranAs, Recovery: result.Recovery})
			failure := result.Refusal
			if result.Err != nil {
				failure = result.Err.Error()
			} else if result.Failed {
				failure = "failed"
			}
			batch.Observe(ranAs, call.Function.Arguments, failure, result.Output, result.EvidenceIncomplete || result.Recovery != nil)
			return nil
		})
		if err != nil {
			return fail(err)
		}
		decision = loop.Finish(batch)
	}
}
