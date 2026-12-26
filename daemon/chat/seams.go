package chat

import (
	"context"
	"fmt"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// SetPromptComposer wires the quick-chat kind's renderer. An ERROR from
// fn FAILS the exchange before the model call: chat never runs on a
// broken or accidentally empty kind. Nil = no system prompt.
// SetPromptComposer sets the quick-chat kind's renderer: one system
// message per exchange, the recall inside it as the context section (27).
func (s *Service) SetPromptComposer(fn func(ctx context.Context, text string) (string, error)) {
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
func (s *Service) SendIn(ctx context.Context, sessionID, text, providerName, model string) SendOutcome {
	epoch := s.clearEpoch.Load()
	sess, err := s.resolveSession(sessionID)
	if err != nil {
		return SendOutcome{Err: err}
	}
	if s.isResearch(sess) || (s.researchPath != nil && registry.IsAgentCommand(text)) {
		return s.researchLocked(ctx, sess.ID, text, providerName, model, epoch)
	}
	return s.runExchange(ctx, sess, text, providerName, model, epoch, nil, nil)
}

// SendStreamIn runs the same serialized exchange, streaming volatile
// deltas (reasoning, then/interleaved content) to onDelta and to the
// bus (coalesced). Persistence semantics are IDENTICAL to SendIn: rows
// append in the same order, the assistant row persists once at
// completion with its reasoning, and durable-before-volatile holds on
// every emit. Research sessions and `$<agent>` commands run through the
// engine pipeline; for `$<agent>` sends, the final answer is also
// delivered to onDelta so streaming CLI/HTTP callers display it live.
func (s *Service) SendStreamIn(ctx context.Context, sessionID, text, providerName, model string, onDelta func(Delta)) SendOutcome {
	epoch := s.clearEpoch.Load()
	sess, err := s.resolveSession(sessionID)
	if err != nil {
		return SendOutcome{Err: err}
	}
	isAgentCmd := s.researchPath != nil && registry.IsAgentCommand(text)
	if s.isResearch(sess) || isAgentCmd {
		out := s.researchLocked(ctx, sess.ID, text, providerName, model, epoch)
		if isAgentCmd && onDelta != nil && out.Err == nil {
			for i := len(out.Rows) - 1; i >= 0; i-- {
				if out.Rows[i].Role == "assistant" && out.Rows[i].Content != "" {
					onDelta(Delta{Kind: "content", Text: out.Rows[i].Content})
					break
				}
			}
		}
		return out
	}
	sc, ok := s.completer.(StreamingCompleter)
	if !ok {
		// Degenerate but honest: the completer cannot stream.
		return s.runExchange(ctx, sess, text, providerName, model, epoch, nil, nil)
	}
	coal := newDeltaCoalescer(s, sess.ID, onDelta)
	defer coal.close()
	complete := func(ctx context.Context, p providers.Provider, token string, messages []providers.ChatMessage, offered []providers.ChatToolDef) (providers.ChatResponse, error) {
		return sc.ChatCompletionStream(ctx, p, model, token, messages, offered, func(d providers.ChatStreamDelta) {
			coal.push(Delta{Kind: string(d.Kind), Text: d.Text})
		})
	}
	return s.runExchange(ctx, sess, text, providerName, model, epoch, complete, coal.flush)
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
	if sessionID == DefaultSessionID {
		s.sendMu.Lock()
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
