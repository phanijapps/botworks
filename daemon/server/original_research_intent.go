package server

import (
	"encoding/json"
	"fmt"

	"zbot/daemon/server/apigen"
	"zbot/shard/engine/store"
)

// originalResearchIntent exposes only durable original state; latest per-run
// analysis remains a separate field in the session response.
func (s *Server) originalResearchIntent(sessionID string) (*apigen.OriginalResearchIntent, error) {
	if err := s.db.RecoverLegacyResearchIntent(sessionID); err != nil {
		return nil, err
	}
	item, err := s.db.ResearchIntent(sessionID)
	if err != nil || item == nil {
		return nil, err
	}
	if item.Goal == "" {
		return nil, nil
	}
	result := &apigen.OriginalResearchIntent{Goal: item.Goal, AnalysisAvailability: apigen.OriginalResearchIntentAnalysisAvailability(item.Availability)}
	if item.AnalysisJSON != "" {
		var analysis apigen.IntentAnalysisPayload
		if err := json.Unmarshal([]byte(item.AnalysisJSON), &analysis); err != nil {
			return nil, fmt.Errorf("decode original research analysis: %w", err)
		}
		result.Analysis = &analysis
	}
	if item.EventID != "" {
		id := apigen.Id(item.EventID)
		result.AnalysisEventId = &id
	}
	if item.ExecutionID != "" {
		id := apigen.Id(item.ExecutionID)
		result.AnalysisExecutionId = &id
	}
	return result, nil
}

func (s *Server) loadOriginalResearchIntent(session *store.Session, state *apigen.SessionState) error {
	if session.Type != "research" {
		return nil
	}
	original, err := s.originalResearchIntent(session.ID)
	if err != nil {
		return err
	}
	state.OriginalResearchIntent = original
	return nil
}
