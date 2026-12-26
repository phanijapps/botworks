package server

import (
	"context"
	"encoding/json"
	"errors"

	"zbot/daemon/server/apigen"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

// latestGoalPlan reconstructs the latest committed plan by insertion order.
func (s *Server) latestGoalPlan(sessionID string) (*apigen.GoalPlan, error) {
	event, err := s.db.LatestEventOfKind(sessionID,
		string(domain.EventPlanCreated), string(domain.EventPlanUpdated),
		string(domain.EventPlanStepStarted), string(domain.EventPlanStepCompleted),
		string(domain.EventPlanStepFailed), string(domain.EventPlanStepCancelled))
	if err != nil || event == nil {
		return nil, err
	}
	var payload struct {
		GoalPlan *apigen.GoalPlanEvent `json:"goal_plan"`
	}
	if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil {
		return nil, err
	}
	if payload.GoalPlan == nil {
		return nil, nil
	}
	return &payload.GoalPlan.Plan, nil
}

func (s *Server) loadGoalState(ctx context.Context, sessionID string, state *apigen.SessionState) error {
	plan, err := s.latestGoalPlan(sessionID)
	if err != nil {
		return err
	}
	state.GoalPlan = plan
	event, err := s.db.LatestEventOfKind(sessionID, string(domain.EventGoalProgress))
	if err != nil {
		return err
	}
	if event != nil {
		var payload struct {
			GoalProgress *apigen.GoalProgress `json:"goal_progress"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil {
			return err
		}
		state.GoalProgress = payload.GoalProgress
	}
	attempt, err := s.db.LatestRecoverableAttempt(sessionID)
	if err != nil || attempt == nil {
		return err
	}
	packet, err := s.db.BuildSynthesisPacket(ctx, sessionID, attempt.ID)
	if errors.Is(err, store.ErrSynthesisUnavailable) {
		return nil
	}
	if errors.Is(err, store.ErrSynthesisContextLimit) || errors.Is(err, store.ErrSynthesisEncoding) {
		// Expose a typed reason without claiming the evidence was authorized.
		reason := apigen.ContextLimit
		if errors.Is(err, store.ErrSynthesisEncoding) {
			reason = apigen.UnsupportedEncoding
		}
		state.SynthesisCandidate = &apigen.SynthesisCandidate{AttemptId: attempt.ID, ExecutionId: attempt.ExecutionID, Status: apigen.SynthesisCandidateStatus(attempt.Status), UnavailableReason: &reason}
		return nil
	}
	if err != nil {
		return err
	}
	if s.synthesis == nil {
		return nil
	}
	if reuseErr := s.synthesis.CanReuse(sessionID, packet.Agent, packet.Evidence); reuseErr != nil {
		if errors.Is(reuseErr, store.ErrSynthesisEncoding) {
			reason := apigen.UnsupportedEncoding
			state.SynthesisCandidate = &apigen.SynthesisCandidate{AttemptId: attempt.ID, ExecutionId: attempt.ExecutionID, Status: apigen.SynthesisCandidateStatus(attempt.Status), UnavailableReason: &reason}
		}
		return nil
	}
	state.SynthesisCandidate = &apigen.SynthesisCandidate{AttemptId: attempt.ID, ExecutionId: attempt.ExecutionID, Status: apigen.SynthesisCandidateStatus(attempt.Status)}
	return nil
}
