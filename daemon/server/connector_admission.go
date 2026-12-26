package server

import (
	"context"
	"errors"
	"time"

	"zbot/daemon/connectorworker"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

var (
	errConnectorSessionGone = errors.New("the provisioned connector session was removed")
	errConnectorAssignment  = errors.New("the connector session assignment changed")
)

type connectorStorageError struct{ error }

// AdmitConnectorGoal recovers a keyed result or admits a goal for the pinned
// lead. Session provisioning and normal admission share the session lease.
func (s *Server) AdmitConnectorGoal(ctx context.Context, work connectorworker.DispatchGoal, hooks connectorworker.DispatchHooks) (connectorworker.DispatchResult, error) {
	request := domain.GoalRequest{SessionID: work.Session, Goal: work.Text, Agent: work.Agent}
	guard := func(commit func() error) error {
		err := hooks.Authorized(commit)
		if err != nil && !errors.Is(err, connectorworker.ErrDispatchRevoked) && !errors.Is(err, connectorworker.ErrDispatchPaused) {
			return &connectorStorageError{err}
		}
		return err
	}
	row, err := s.admitGoal(ctx, request, work.Submission, goalAdmission{
		prepare: func(session *store.Session) error {
			evidence, err := s.db.GoalAdmissionEvidence(ctx, work.Session, work.Submission)
			if err != nil {
				return err
			}
			if evidence != nil {
				return &connectorSessionRemoved{evidence: evidence}
			}
			return s.prepareConnectorSession(session, work, hooks.Provisioned, guard)
		},
		guard: guard, retainEvidence: true,
	})
	if err != nil {
		return connectorAdmissionFailure(work.KnownRun, err)
	}
	if row == nil {
		return connectorworker.DispatchResult{}, errGoalUnavailable
	}
	return connectorResult(row), nil
}

// ForgetConnectorAdmission releases evidence only after the worker ledger has
// recorded a terminal receipt.
func (s *Server) ForgetConnectorAdmission(ctx context.Context, session, submission string) error {
	return s.db.ForgetGoalAdmissionEvidence(ctx, session, submission)
}

type connectorSessionRemoved struct{ evidence *store.GoalSubmission }

func (e *connectorSessionRemoved) Error() string { return errConnectorSessionGone.Error() }

func (s *Server) reconcileConnectorRun(ctx context.Context, session, id string, previous *store.GoalSubmission) (*store.GoalSubmission, error) {
	release, ok := s.chat.TrySessionLease(session)
	if !ok {
		return previous, nil
	}
	defer release()
	row, err := s.db.ReadGoalSubmission(session, id)
	if err != nil || row == nil || row.Status != "running" {
		return row, err
	}
	if err := s.db.InterruptIdleGoalSubmission(ctx, session, row.RunID); err != nil {
		return nil, err
	}
	return s.db.ReadGoalSubmission(session, id)
}

func (s *Server) prepareConnectorSession(session *store.Session, work connectorworker.DispatchGoal,
	provisioned func(string) error, guard func(func() error) error,
) error {
	if work.KnownRun != "" || work.ProvisionedSession != "" &&
		(session == nil || session.CreatedAt.Format(time.RFC3339Nano) != work.ProvisionedSession) {
		return errConnectorSessionGone
	}
	if session != nil && !matchesConnectorSession(session, work.Agent, work.Ward) {
		return errConnectorAssignment
	}
	if work.ProvisionedSession != "" {
		return guard(func() error { return nil })
	}
	return guard(func() error {
		if session == nil {
			if err := s.db.CreateResearchSession(work.Session, "", work.Agent, work.Ward); err != nil {
				return err
			}
			var err error
			session, err = s.db.Session(work.Session)
			if err != nil || session == nil {
				return errors.Join(errGoalUnavailable, err)
			}
		}
		return provisioned(session.CreatedAt.Format(time.RFC3339Nano))
	})
}

func matchesConnectorSession(session *store.Session, agent, ward string) bool {
	return session.Type == string(domain.SessionTypeResearch) && session.Agent == agent && session.Ward == ward
}

func connectorAdmissionFailure(knownRun string, err error) (connectorworker.DispatchResult, error) {
	out := connectorworker.DispatchResult{Run: knownRun, Status: "cancelled"}
	var storage *connectorStorageError
	var engine *goalEngineError
	var removed *connectorSessionRemoved
	switch {
	case errors.Is(err, errGoalBusy), errors.Is(err, connectorworker.ErrDispatchPaused):
		return connectorworker.DispatchResult{}, nil
	case errors.As(err, &removed):
		if removed.evidence.Status != "running" {
			return connectorResult(removed.evidence), nil
		}
		out.Run, out.Code = removed.evidence.RunID, "session_removed"
	case errors.Is(err, errConnectorSessionGone):
		out.Code = "session_removed"
	case errors.Is(err, errConnectorAssignment), errors.Is(err, connectorworker.ErrDispatchRevoked),
		errors.Is(err, registry.ErrAgentAssignment):
		out.Code = "route_revoked"
	case errors.As(err, &storage), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return connectorworker.DispatchResult{}, err
	case errors.As(err, &engine), errors.Is(err, errGoalConflict), errors.Is(err, errGoalNormalize):
		out.Status, out.Code = "failed", "admission_failed"
	default:
		return connectorworker.DispatchResult{}, err
	}
	return out, nil
}

func connectorResult(row *store.GoalSubmission) connectorworker.DispatchResult {
	result := connectorworker.DispatchResult{Run: row.RunID, Status: row.Status}
	switch row.Status {
	case "failed":
		result.Code = "run_failed"
	case "cancelled":
		result.Code = "run_cancelled"
	case "interrupted":
		result.Code = "run_interrupted"
	case "completed":
		result.ReplyEligible = row.ResultMessageID != "" && row.ResultText != ""
	}
	return result
}

// ConnectorReplyAnswer returns the final answer belonging to exactly this admitted run.
func (s *Server) ConnectorReplyAnswer(ctx context.Context, session, submission, run string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	row, err := s.db.ReadGoalSubmission(session, submission)
	if err != nil || row == nil {
		return "", err
	}
	if row.RunID != run || row.Status != "completed" || row.ResultMessageID == "" {
		return "", nil
	}
	return row.ResultText, nil
}
