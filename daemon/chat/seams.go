package chat

import (
	"context"
	"errors"
	"fmt"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/skills"
	"zbot/zh/domain"
)

// ComposedPrompt is what the quick-chat kind renders for one send (S0):
// System, the system message: the kind without what changes per message,
// so the same bytes on every send while the kind and the active ward are
// unchanged — a provider's prompt cache can serve it, and the history under
// it. Turn is the section fed by the message's recall: it rides the request's
// message for this turn alone and is never stored. An empty Turn rode nothing. Offer is the
// skills proposer's block (S3): reference data offered before the first
// call, placed after the recall; a picked send carries none.
type ComposedPrompt struct {
	System, Turn, Offer string
	RecallFacts         []string // request-local coverage for the soft allowance
	OfferTier           int      // which proposer offered: 1 the built-in ranker, 2 the decision model (U2)
}

// SetPromptComposer sets the quick-chat kind's renderer: one system message
// per exchange, stable across sends, with the recall in the turn (27, S0).
func (s *Service) SetPromptComposer(fn func(ctx context.Context, text string) (ComposedPrompt, error)) {
	s.composer = fn
}

// SetExtraTools mounts additional tool planes on every exchange (the
// ward plane: wards index + structural + file tools).
func (s *Service) SetExtraTools(fn func() []domain.Tool) { s.extraTools = fn }

// SetExtraToolsForModel mounts tools with the resolved provider's identity.
func (s *Service) SetExtraToolsForModel(fn func(string, providers.Provider, string) []domain.Tool) {
	if fn == nil {
		s.extraToolsForModel = nil
		return
	}
	s.extraToolsForModel = func(sessionID string, provider providers.Provider, model string) ([]domain.Tool, ExchangeCard) {
		return fn(sessionID, provider, model), nil
	}
}

// SetExchangeTools supplies model-scoped tools and an optional per-exchange card publisher.
func (s *Service) SetExchangeTools(fn func(string, providers.Provider, string) ([]domain.Tool, ExchangeCard)) {
	s.extraToolsForModel = fn
}

// SetModelPolicy checks the resolved provider before a lean model call.
func (s *Service) SetModelPolicy(fn func(string, providers.Provider, string) error) {
	s.modelPolicy = fn
}

// SetActiveWard wires the Active Ward section renderer (composed after
// the persona when the session hosts a ward).
func (s *Service) SetActiveWard(fn func() string) { s.activeWard = fn }

// staticProvider serves a fixed tool list (mounting extra planes like
// the ward tools without a registry).
type staticProvider struct{ list []domain.Tool }

// Tools returns the fixed list.
func (p staticProvider) Tools() []domain.Tool { return p.list }

// SetResearchPath wires the research-session execution route: the full
// engine pipeline (intent analysis, skills, wards, delegation) in the
// named session. Chat sessions always run the lean exchange; research
// sessions never do when this is wired. The persona is the SAME on
// both routes.
func (s *Service) SetResearchPath(fn func(ctx context.Context, sessionID, text, providerName, model string) SendOutcome) {
	s.researchPath = fn
}

// SendIn runs one serialized exchange in the named session (synchronous:
// no deltas). The session's TYPE routes: chat → the lean exchange,
// research → the engine pipeline when wired.
func (s *Service) SendIn(ctx context.Context, sessionID, text, providerName, model string, opts ...SendOption) (out SendOutcome) {
	ctx, owner := domain.BeginTurn(ctx, domain.DirectChat)
	defer func() { owner.Finish(domain.Classify(out.Err)) }()
	admission := domain.StartPhase(ctx, domain.Admission)
	var o sendOptions
	for _, opt := range opts {
		opt(&o)
	}
	epoch := s.clearEpoch.Load()
	resolution := domain.StartPhase(ctx, domain.SessionResolution)
	sess, err := s.resolveSession(sessionID)
	resolution.End(err)
	admission.End(err)
	if err != nil {
		return SendOutcome{Err: err}
	}
	if o.pick != nil && (s.isResearch(sess) || (s.researchPath != nil && registry.IsAgentCommand(text))) {
		return SendOutcome{Err: refusePick("a picked skill rides a plain Quick Chat message")}
	}
	if s.isResearch(sess) || (s.researchPath != nil && registry.IsAgentCommand(text)) {
		return s.researchLocked(ctx, sess.ID, text, providerName, model, epoch)
	}
	return s.runExchange(ctx, sess, text, providerName, model, epoch, nil, nil, o.pick)
}

// SendStreamIn runs the same serialized exchange, streaming volatile
// deltas (reasoning, then/interleaved content) to onDelta and to the
// bus (coalesced). Persistence semantics are IDENTICAL to SendIn: rows
// append in the same order, the assistant row persists once at
// completion with its reasoning, and durable-before-volatile holds on
// every emit. Research sessions and `$<agent>` commands run through the
// engine pipeline; for `$<agent>` sends, the final answer is also
// delivered to onDelta so streaming CLI/HTTP callers display it live.
func (s *Service) SendStreamIn(ctx context.Context, sessionID, text, providerName, model string, onDelta func(Delta), opts ...SendOption) (out SendOutcome) {
	ctx, owner := domain.BeginTurn(ctx, domain.DirectChat)
	defer func() { owner.Finish(domain.Classify(out.Err)) }()
	admission := domain.StartPhase(ctx, domain.Admission)
	var o sendOptions
	for _, opt := range opts {
		opt(&o)
	}
	epoch := s.clearEpoch.Load()
	resolution := domain.StartPhase(ctx, domain.SessionResolution)
	sess, err := s.resolveSession(sessionID)
	resolution.End(err)
	admission.End(err)
	if err != nil {
		return SendOutcome{Err: err}
	}
	isAgentCmd := s.researchPath != nil && registry.IsAgentCommand(text)
	if s.isResearch(sess) || isAgentCmd {
		out = s.researchLocked(ctx, sess.ID, text, providerName, model, epoch)
		if isAgentCmd && onDelta != nil && out.Err == nil {
			for i := len(out.Rows) - 1; i >= 0; i-- {
				if out.Rows[i].Role == "assistant" && out.Rows[i].Content != "" {
					delivery := domain.StartPhase(ctx, domain.Delivery)
					onDelta(Delta{Kind: "content", Text: out.Rows[i].Content})
					delivery.End(nil)
					break
				}
			}
		}
		return out
	}
	sc, ok := s.completer.(StreamingCompleter)
	if !ok {
		// Degenerate but honest: the completer cannot stream.
		return s.runExchange(ctx, sess, text, providerName, model, epoch, nil, nil, o.pick)
	}
	coal := newDeltaCoalescer(s, sess.ID, onDelta)
	defer coal.close()
	complete := func(ctx context.Context, p providers.Provider, token string, messages []providers.ChatMessage, offered []providers.ChatToolDef) (providers.ChatResponse, error) {
		return sc.ChatCompletionStream(ctx, p, model, token, messages, offered, func(d providers.ChatStreamDelta) {
			if d.Text != "" && !d.Fallback {
				switch d.Kind {
				case providers.DeltaContent:
					domain.TurnFrom(ctx).First(domain.FirstAnswer)
				case providers.DeltaReasoning:
					domain.TurnFrom(ctx).First(domain.FirstReasoning)
				}
			}
			coal.push(Delta{Kind: string(d.Kind), Text: d.Text})
			if d.Kind == providers.DeltaContent && d.Text != "" && onDelta != nil {
				domain.TurnFrom(ctx).First(domain.FirstDelivery)
			}
		})
	}
	return s.runExchange(ctx, sess, text, providerName, model, epoch, complete, coal.flush, o.pick)
}

// TryLeanClear excludes quick-chat exchanges and invalidates queued sends.
func (s *Service) TryLeanClear() (func(bool), bool) {
	if !s.sendMu.TryLock() {
		return nil, false
	}
	return func(cleared bool) {
		if cleared {
			s.clearEpoch.Add(1)
		}
		s.sendMu.Unlock()
	}, true
}

// SessionBusy reports whether a run or deletion holds the session's
// lease. Use AdmitStream, not a check alone, to open an SSE exchange.
func (s *Service) SessionBusy(sessionID string) bool {
	s.busyMu.Lock()
	defer s.busyMu.Unlock()
	return s.busy[sessionID]
}

type streamLeaseKey struct{}

type streamLease struct {
	service *Service
	id      string
}

// AdmitStream leases and revalidates sessions before SSE headers open so
// overlapping streams (including `$<agent>` runs on DefaultSessionID) fail
// with HTTP 409 session_busy before 200 SSE headers are written.
func (s *Service) AdmitStream(ctx context.Context, sessionID string) (context.Context, func(), error) {
	if sessionID == "" {
		sessionID = DefaultSessionID
	}
	release, ok := s.TrySessionLease(sessionID)
	if !ok {
		return ctx, nil, fmt.Errorf("%w: %s", ErrSessionBusy, sessionID)
	}
	if sessionID != DefaultSessionID {
		if _, err := s.resolveSession(sessionID); err != nil {
			release()
			return ctx, nil, err
		}
	}
	return context.WithValue(ctx, streamLeaseKey{}, streamLease{service: s, id: sessionID}), release, nil
}

// SyncIn pages one session's transcript for clients (empty session id
// = the default quick chat). Unknown ids fail typed (ErrUnknownSession
// → 404) — sync is session-scoped like every other chat operation.
func (s *Service) SyncIn(sessionID string, afterSeq int64, limit int) ([]store.Message, int64, bool, error) {
	sess, err := s.resolveSession(sessionID)
	if err != nil {
		return nil, 0, false, err
	}
	sessionID = sess.ID
	rows, err := s.store.Replay(sessionID, afterSeq, limit)
	if err != nil {
		return nil, 0, false, err
	}
	next := afterSeq
	for _, r := range rows {
		if r.Seq > next {
			next = r.Seq
		}
	}
	latest, err := s.store.LatestSeq(sessionID)
	if err != nil {
		return nil, 0, false, err
	}
	return rows, next, latest > next, nil
}

// TailIn is SyncIn's mirror: the LAST `limit` rows strictly below
// beforeSeq (0 = from the end), ascending; next is the lowest returned seq
// (the cursor for the page before it), truncated when rows exist below
// (web-replay-parity D-W3).
func (s *Service) TailIn(sessionID string, beforeSeq int64, limit int) ([]store.Message, int64, bool, error) {
	sess, err := s.resolveSession(sessionID)
	if err != nil {
		return nil, 0, false, err
	}
	rows, err := s.store.Tail(sess.ID, beforeSeq, limit)
	if err != nil || len(rows) == 0 {
		return rows, 0, false, err
	}
	lowest := rows[0].Seq
	more, err := s.store.HasRowsBelow(sess.ID, lowest)
	if err != nil {
		return nil, 0, false, err
	}
	return rows, lowest, more, nil
}

// researchLocked runs the research/agent path under the session's busy guard.
// On DefaultSessionID it also serializes on sendMu and honors clearEpoch so
// ordinary Quick Chat, `$<agent>` runs, ClearChat, and vault deletion can never
// race over exec-root-default.
func (s *Service) researchLocked(ctx context.Context, sessionID, text, providerName, model string, epoch uint64) SendOutcome {
	path := domain.AgentSession
	if sessionID == DefaultSessionID {
		path = domain.AgentChat
	}
	domain.TurnFrom(ctx).SetPath(path)
	if sessionID == DefaultSessionID {
		wait := domain.StartPhase(ctx, domain.LockWait)
		s.sendMu.Lock()
		wait.End(nil)
		defer s.sendMu.Unlock()
		if s.clearEpoch.Load() != epoch {
			return SendOutcome{Err: fmt.Errorf("chat: session was cleared before the exchange began")}
		}
	}
	if lease, ok := ctx.Value(streamLeaseKey{}).(streamLease); ok && lease.service == s && lease.id == sessionID {
		return s.runResearchWithAttachments(ctx, sessionID, text, providerName, model)
	}
	release, ok := s.TrySessionLease(sessionID)
	if !ok {
		return SendOutcome{Err: fmt.Errorf("%w: %s", ErrSessionBusy, sessionID)}
	}
	defer release()
	// Admission follows the initial routing read. Deletion may have won
	// in between; don't let the research engine recreate the old ID.
	if _, err := s.resolveSession(sessionID); err != nil {
		return SendOutcome{Err: err}
	}
	return s.runResearchWithAttachments(ctx, sessionID, text, providerName, model)
}

func (s *Service) runResearchWithAttachments(ctx context.Context, session, text, provider, model string) SendOutcome {
	if previous := s.attachmentOutcome(ctx, session); previous != nil {
		return *previous
	}
	return s.researchPath(ctx, session, text, provider, model)
}

func (s *Service) attachmentOutcome(ctx context.Context, session string) *SendOutcome {
	send := store.AttachmentSendFrom(ctx)
	if send.ID == "" {
		return nil
	}
	message, status, err := s.store.AttachmentRetry(ctx, session, send)
	if err != nil {
		return &SendOutcome{Err: err}
	}
	if message != nil {
		return &SendOutcome{Rows: []store.Message{*message}, EndCursor: message.Seq}
	}
	if status == "queued" || status == "unknown" {
		return &SendOutcome{Err: store.ErrAttachmentConflict}
	}
	if err := s.store.ValidateAttachmentFiles(ctx, session, send, status == "undelivered"); err != nil {
		return &SendOutcome{Err: err}
	}
	return nil
}

// A stream already owns its lease before committing the response headers.
func (s *Service) sessionLease(ctx context.Context, sessionID string) (func(), bool) {
	if lease, ok := ctx.Value(streamLeaseKey{}).(streamLease); ok && lease.service == s && lease.id == sessionID {
		return func() {}, true
	}
	return s.TrySessionLease(sessionID)
}

// TrySessionLease excludes overlapping named runs and deletion until the
// caller releases it. Release exactly once after the operation drains.
func (s *Service) TrySessionLease(sessionID string) (release func(), ok bool) {
	s.busyMu.Lock()
	defer s.busyMu.Unlock()
	if s.vaultDeleting || s.busy[sessionID] {
		return nil, false
	}
	if s.busy == nil {
		s.busy = map[string]bool{}
	}
	s.busy[sessionID] = true
	return func() {
		s.busyMu.Lock()
		delete(s.busy, sessionID)
		s.busyMu.Unlock()
	}, true
}

// TryVaultDeletion excludes lean exchanges and every admitted named run.
// Release after the ward and its sessions have reached a durable decision.
func (s *Service) TryVaultDeletion() (func(), bool) {
	if !s.sendMu.TryLock() {
		return nil, false
	}
	s.busyMu.Lock()
	if s.vaultDeleting || len(s.busy) != 0 {
		s.busyMu.Unlock()
		s.sendMu.Unlock()
		return nil, false
	}
	s.vaultDeleting = true
	s.busyMu.Unlock()
	return func() {
		s.busyMu.Lock()
		s.vaultDeleting = false
		s.busyMu.Unlock()
		s.sendMu.Unlock()
	}, true
}

// SetWardEvictor wires Quick Chat's independently owned ward host.
func (s *Service) SetWardEvictor(fn func(string)) { s.clearWard = fn }

// EvictWard clears Quick Chat's active ward while deletion owns the gate.
func (s *Service) EvictWard(name string) {
	if s.clearWard != nil {
		s.clearWard(name)
	}
}

// isResearch reports whether the exchange should run the research
// pipeline: the session is typed research AND the path is wired
// (unwired falls back to the lean exchange — wiring-incomplete tests).
func (s *Service) isResearch(sess *store.Session) bool {
	return domain.NormalizeSessionType(sess.Type) == domain.SessionTypeResearch && s.researchPath != nil
}

// resolveSession loads the session row for routing, creating the
// default quick-chat on first use. Unknown ids are typed errors
// (ErrUnknownSession); the server maps those to 404.
func (s *Service) resolveSession(sessionID string) (*store.Session, error) {
	if sessionID == "" {
		sessionID = DefaultSessionID
	}
	sess, err := s.store.Session(sessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		if sessionID != DefaultSessionID {
			return nil, fmt.Errorf("%w: %s", ErrUnknownSession, sessionID)
		}
		if err := s.store.EnsureSessionShell(sessionID, string(domain.SessionTypeChat)); err != nil {
			return nil, err
		}
		sess, err = s.store.Session(sessionID)
		if err != nil {
			return nil, err
		}
		if sess == nil {
			return nil, fmt.Errorf("chat: default session vanished after ensure")
		}
	}
	return sess, nil
}

// streamCompleteFn bridges the shared exchange loop to a completion call;
// nil means the synchronous completer. Streaming implementations return the
// assembled response (the provider client assembles fragments).
type streamCompleteFn func(ctx context.Context, p providers.Provider, token string, messages []providers.ChatMessage, offered []providers.ChatToolDef) (providers.ChatResponse, error)

// A picked skill (S2a): the person chose a skill for one message. The
// handler prepares it before anything is stored — PreparePick — and hands
// the exchange what was prepared — WithPreparedPick. A refusal is typed:
// ErrSkillRefused, its reason in the message.

// ErrSkillRefused is wrapped by every refusal of a picked skill.
var ErrSkillRefused = errors.New("chat: the picked skill was refused")

// SkillRefusal is a refused pick and why.
type SkillRefusal struct{ Reason string }

func (e *SkillRefusal) Error() string { return e.Reason }
func (e *SkillRefusal) Unwrap() error { return ErrSkillRefused }

func refusePick(reason string) error { return &SkillRefusal{Reason: reason} }

// SkillPicker admits a pick for a session: the same rows and roots the verb
// uses, the same rules, a person-only skill refused. It returns a
// *SkillRefusal for a refusal; any other error is a failure, not a verdict.
type SkillPicker func(ctx context.Context, sessionID, name, hash string) (*skills.PreparedPick, error)

type sendOptions struct{ pick *skills.PreparedPick }

// SendOption varies one send.
type SendOption func(*sendOptions)

// WithPreparedPick hands the exchange a pick the handler prepared.
func WithPreparedPick(p *skills.PreparedPick) SendOption { return func(o *sendOptions) { o.pick = p } }

// SetSkillPicker installs the pick's admission (S2a). Nil = no picks.
func (s *Service) SetSkillPicker(fn SkillPicker) { s.skillPicker = fn }

// SkillOfferer decides, for one message, which skills the model is offered —
// before the person's row is stored (U1), so the row is born remembering
// them: the suggestions, or none, and the tier that made them, 0 when
// suggestions are off.
type SkillOfferer func(ctx context.Context, text string) ([]skills.Suggestion, int)

// SetSkillOfferer installs the proposer's decision (U2). Nil = no offers.
func (s *Service) SetSkillOfferer(fn SkillOfferer) { s.skillOffer = fn }

// PreparePick admits a picked skill for a send, storing nothing and taking
// no lock: what it returns is immutable, and it is what the exchange will
// deliver. A pick rides a plain Quick Chat message only — a research session
// or a leading agent command is refused before the picker is asked.
func (s *Service) PreparePick(ctx context.Context, sessionID, text, name, hash string) (*skills.PreparedPick, error) {
	if s.skillPicker == nil {
		return nil, refusePick("skill_pick: skills are not available in this chat")
	}
	sess, err := s.resolveSession(sessionID)
	if err != nil {
		return nil, err
	}
	if s.isResearch(sess) || registry.IsAgentCommand(text) {
		return nil, refusePick("skill_pick: a picked skill rides a plain Quick Chat message")
	}
	return s.skillPicker(ctx, sessionID, name, hash)
}
