package server

import (
	"zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/store"
)

// originalResearchIntent exposes the durable original state: the goal and
// whether an analysis was recorded before the analyst left (38c — none is
// made or exposed since).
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
