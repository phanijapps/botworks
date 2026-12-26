package store

import (
	"encoding/json"
	"fmt"
	"log"

	"zbot/zh/domain"
)

// PreparedResearchIntent is what PrepareResearchIntent resolves: whether the
// session is a research session, whether this call claimed its intent (and
// so owns it), the original goal, and the saved analysis when available.
type PreparedResearchIntent struct {
	Research bool
	Owner    bool
	Goal     string
	Analysis *domain.IntentAnalysisPayload
}

// PrepareResearchIntent runs on the common goal admission path so chat and
// direct engine requests share the same session semantics. It lives here,
// beside the five store primitives it sequences (claim, recover, discard,
// abandon, read), rather than in the composition root: it is a store
// transaction procedure, not wiring. On any failure it discards an
// unstarted claim and abandons the root execution, so a failed admission
// leaves nothing behind.
func (s *Store) PrepareResearchIntent(sessionID, goal string) (out PreparedResearchIntent, retErr error) {
	created, claimed := false, false
	defer func() {
		if retErr == nil {
			return
		}
		if claimed {
			if err := s.DiscardUnstartedResearchClaim(sessionID, goal); err != nil {
				log.Printf("zbotd: discard failed research claim: %v", err)
			}
		}
		if created || claimed {
			if err := s.AbandonExecution("exec-root-"+sessionID, "interrupted: research preparation failed"); err != nil {
				log.Printf("zbotd: abandon failed research preparation: %v", err)
			}
		}
	}()
	session, err := s.Session(sessionID)
	if err != nil {
		return out, err
	}
	if session == nil {
		if err = s.EnsureSessionShell(sessionID, string(domain.SessionTypeResearch)); err != nil {
			return out, err
		}
		created = true
	} else if session.Type != string(domain.SessionTypeResearch) {
		return out, nil
	}
	if err = s.RecoverLegacyResearchIntent(sessionID); err != nil {
		return out, err
	}
	claimed, err = s.ClaimResearchIntent(sessionID, goal)
	if err != nil {
		return out, err
	}
	original, err := s.ResearchIntent(sessionID)
	if err != nil {
		return out, err
	}
	if original == nil {
		return out, fmt.Errorf("original research intent unavailable")
	}
	if len(original.Goal) > 64*1024 {
		return out, fmt.Errorf("original research goal exceeds the context limit; use a larger context or narrower task")
	}
	var analysis *domain.IntentAnalysisPayload
	if original.Availability == "available" && original.AnalysisJSON != "" {
		var saved domain.IntentAnalysisPayload
		if err = json.Unmarshal([]byte(original.AnalysisJSON), &saved); err != nil {
			return out, fmt.Errorf("original research analysis is invalid: %w", err)
		}
		analysis = &saved
	}
	return PreparedResearchIntent{Research: true, Owner: claimed, Goal: original.Goal, Analysis: analysis}, nil
}
