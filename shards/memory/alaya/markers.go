package alaya

import (
	"context"
	"strings"

	"zbot/zh/domain"
)

// MarkDistilled records the distiller checkpoint for one session
// (trusted host op; the marker lives in alaya's metadata).
func (s *System) MarkDistilled(ctx context.Context, sessionID string, attempts int, deadLetter bool) error {
	return s.withDriver(func(drv driver) error { return drv.MarkDistilled(ctx, sessionID, attempts, deadLetter) })
}

// MarkDistillationFailure records a FAILED attempt with its reason (A3):
// the health surface and the next agent read why, not just how often.
func (s *System) MarkDistillationFailure(ctx context.Context, sessionID string, attempts int, deadLetter bool, reason, errorCode string) error {
	return s.withDriver(func(drv driver) error {
		return drv.MarkDistillationFailure(ctx, sessionID, attempts, deadLetter, boundReason(reason), errorCode)
	})
}

// ErrAlreadyDistilled refuses re-queueing a session that was distilled
// successfully — a success marker is terminal.
var ErrAlreadyDistilled = domain.NewAlayaError(domain.ErrConflict, "session is already distilled")

// RequeueDistillation clears a dead-lettered or retrying session's marker
// so the next pass distils it again (A4). A session with no marker is
// unknown (nothing to re-queue); a success is terminal and refused.
func (s *System) RequeueDistillation(ctx context.Context, sessionID string) error {
	return s.withDriver(func(drv driver) error {
		markers, err := drv.DistillationMarkers(ctx)
		if err != nil {
			return err
		}
		m, ok := markers[sessionID]
		if !ok {
			return domain.NewAlayaError(domain.ErrNotFound, "no distillation marker for session %s", sessionID)
		}
		if !m.DeadLetter && m.Attempts == 0 {
			return ErrAlreadyDistilled
		}
		return drv.ClearDistillationMarker(ctx, sessionID)
	})
}

// OperatorTopic is the session id every operator memory action is emitted
// under (forget_*, entity_retype, distillation_retry) — the contract's
// virtual topic (domain.OperatorTopic).
const OperatorTopic = domain.OperatorTopic

// EmitOperator records one operator action on the Timeline as an
// `alaya_tool_invoked` event (rule 4: no silent work — a re-queue or a
// forget is work). Affected ids only, never content.
func (s *System) EmitOperator(ctx context.Context, tool string, affected []string) {
	s.emit(ctx, tool, "success", "", affected, domain.AlayaHostContext{Source: domain.SourceUser, AgentID: "operator", SessionID: OperatorTopic})
}

// withDriver runs op against the current store under the system lock's
// read of it — closed is closedErr.
func (s *System) withDriver(op func(driver) error) error {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return closedErr
	}
	return op(drv)
}

// boundReason keeps a marker's reason readable and bounded.
func boundReason(reason string) string {
	r := strings.TrimSpace(reason)
	if len([]rune(r)) > domain.DistillationReasonMax { // by RUNE: a reason quotes model-authored names (the briefing cut's class)
		r = string([]rune(r)[:domain.DistillationReasonMax])
	}
	return r
}

// Distilled is the marker as it is NOW for one session — the read a caller
// makes right before it pays for work, when the snapshot it planned from may
// be stale (the distiller, before an extraction).
func (s *System) Distilled(ctx context.Context, sessionID string) (marked bool, attempts int, dead bool, err error) {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return false, 0, false, closedErr
	}
	return drv.Distilled(ctx, sessionID)
}

// DistillationMarkers returns every distillation checkpoint keyed by
// session id (the distiller filters against the session list).
func (s *System) DistillationMarkers(ctx context.Context) (map[string]domain.DistillationMarker, error) {
	s.mu.Lock()
	drv := s.store
	s.mu.Unlock()
	if drv == nil {
		return nil, closedErr
	}
	return drv.DistillationMarkers(ctx)
}
