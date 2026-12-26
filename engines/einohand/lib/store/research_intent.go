package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"zbot/zh/domain"
)

const researchIntentSQL = `CREATE TABLE IF NOT EXISTS research_intents (
 session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
 goal TEXT NOT NULL,
 analysis_availability TEXT NOT NULL DEFAULT 'unavailable',
 analysis_event_id TEXT,
 analysis_execution_id TEXT,
 analysis_json TEXT
);`

// ResearchIntent is the durable original purpose, distinct from per-run state.
type ResearchIntent struct {
	Goal, Availability, EventID, ExecutionID, AnalysisJSON string
}

// ResearchIntent reads the original purpose without mutating historical events.
func (s *Store) ResearchIntent(sessionID string) (*ResearchIntent, error) {
	var v ResearchIntent
	err := s.db.QueryRow(`SELECT goal, analysis_availability, COALESCE(analysis_event_id,''), COALESCE(analysis_execution_id,''), COALESCE(analysis_json,'') FROM research_intents WHERE session_id=?`, sessionID).Scan(&v.Goal, &v.Availability, &v.EventID, &v.ExecutionID, &v.AnalysisJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: research intent: %w", err)
	}
	// Legacy reconstruction cannot prove that the first surviving message was
	// the first message ever. Never expose it as the original purpose.
	if v.Availability == "ambiguous" {
		v.Goal = ""
	}
	return &v, nil
}

// ClaimResearchIntent records the first goal exactly once. Its return value
// says whether this caller won ownership of the original goal.
func (s *Store) ClaimResearchIntent(sessionID, goal string) (bool, error) {
	// A pre-upgrade session must never promote its latest follow-up to original.
	// Root user rows are the durable user-goal evidence available on old sessions.
	result, err := s.db.Exec(`INSERT OR IGNORE INTO research_intents(session_id,goal,analysis_availability)
 SELECT ?, COALESCE((SELECT content FROM messages WHERE session_id=? AND execution_id=? AND role='user' ORDER BY seq LIMIT 1), ?),
 CASE WHEN EXISTS(SELECT 1 FROM messages WHERE session_id=? AND execution_id=? AND role IN ('user','assistant','tool'))
 OR EXISTS(SELECT 1 FROM timeline_events WHERE session_id=? AND kind IN ('analysis_completed','analysis_bypassed','analysis_failed'))
 OR EXISTS(SELECT 1 FROM goal_attempts WHERE session_id=?)
 THEN 'ambiguous' ELSE 'unavailable' END`,
		sessionID, sessionID, "exec-root-"+sessionID, goal, sessionID, "exec-root-"+sessionID, sessionID, sessionID)
	if err != nil {
		return false, fmt.Errorf("store: claim research intent: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	item, err := s.ResearchIntent(sessionID)
	if err != nil {
		return true, err // insert succeeded; let admission clean up its claim
	}
	return item != nil && item.Availability != "ambiguous", nil
}

// CaptureResearchAnalysis saves only a completed, already durable event for
// the original goal. Subsequent runs cannot replace the original analysis.
func (s *Store) CaptureResearchAnalysis(sessionID, goal string, ev domain.TimelineEvent) error {
	return captureResearchAnalysis(s.db, sessionID, goal, ev)
}

type researchAnalysisDB interface {
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
}

func captureResearchAnalysis(db researchAnalysisDB, sessionID, goal string, ev domain.TimelineEvent) error {
	if ev.IntentAnalysis == nil || ev.Kind != domain.EventAnalysisCompleted || ev.ID == "" || ev.ExecutionID == "" {
		return fmt.Errorf("store: original analysis lacks durable identity")
	}
	raw, err := json.Marshal(ev.IntentAnalysis)
	if err != nil {
		return fmt.Errorf("store: encode research analysis: %w", err)
	}
	result, err := db.Exec(`UPDATE research_intents SET analysis_availability='available', analysis_event_id=?, analysis_execution_id=?, analysis_json=?
 WHERE session_id=? AND goal=? AND analysis_json IS NULL AND analysis_availability='unavailable'
 AND EXISTS (SELECT 1 FROM timeline_events WHERE id=? AND session_id=? AND execution_id=? AND kind=?)`,
		ev.ID, ev.ExecutionID, string(raw), sessionID, goal, ev.ID, sessionID, ev.ExecutionID, string(domain.EventAnalysisCompleted))
	if err != nil {
		return fmt.Errorf("store: capture research analysis: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: capture research analysis result: %w", err)
	}
	if count == 0 {
		var currentGoal, eventID string
		readErr := db.QueryRow(`SELECT goal, COALESCE(analysis_event_id,'') FROM research_intents WHERE session_id=?`, sessionID).Scan(&currentGoal, &eventID)
		if readErr != nil && !errors.Is(readErr, sql.ErrNoRows) {
			return readErr
		}
		if readErr == nil && eventID == ev.ID && currentGoal == goal {
			return nil
		}
		return fmt.Errorf("store: original analysis not saved: event or goal could not be attributed")
	}
	return nil
}

// AppendResearchAnalysis commits the completion event and original intent in
// one transaction, so a live event can never precede the associated state.
func (s *Store) AppendResearchAnalysis(goal string, ev domain.TimelineEvent) error {
	payload, err := json.Marshal(map[string]any{"text": ev.Text, "agent": ev.Agent, "intent_analysis": ev.IntentAnalysis})
	if err != nil {
		return fmt.Errorf("store: encode original analysis event: %w", err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin original analysis: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit is harmless
	if err = appendEvent(tx, Event{ID: ev.ID, SessionID: ev.SessionID, ExecutionID: ev.ExecutionID, Kind: string(ev.Kind), Payload: string(payload)}); err != nil {
		return err
	}
	if err = captureResearchAnalysis(tx, ev.SessionID, goal, ev); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("store: commit original analysis: %w", err)
	}
	return nil
}

// RecoverLegacyResearchIntent lazily reconstructs only evidence that can be
// tied to the first durable root user message. Historical events remain intact.
func (s *Store) RecoverLegacyResearchIntent(sessionID string) error {
	item, err := s.ResearchIntent(sessionID)
	if err != nil {
		return err
	}
	if item == nil {
		var goal string
		err = s.db.QueryRow(`SELECT content FROM messages WHERE session_id=? AND execution_id=? AND role='user' ORDER BY seq LIMIT 1`, sessionID, "exec-root-"+sessionID).Scan(&goal)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: find legacy research goal: %w", err)
		}
		if _, err = s.ClaimResearchIntent(sessionID, goal); err != nil {
			return err
		}
		item, err = s.ResearchIntent(sessionID)
		if err != nil || item == nil {
			return err
		}
	}
	// Legacy analyst executions and root messages have no durable attempt
	// linkage. Even equal text and timestamps cannot rule out an earlier
	// analysis whose run failed before writing its goal. Keep it ambiguous.
	return nil
}

// DiscardUnstartedResearchClaim removes only a fresh claim whose original
// goal never reached the durable transcript.
func (s *Store) DiscardUnstartedResearchClaim(sessionID, goal string) error {
	_, err := s.db.Exec(`DELETE FROM research_intents WHERE session_id=? AND goal=? AND NOT EXISTS(SELECT 1 FROM messages WHERE session_id=? AND execution_id=? AND role='user')`, sessionID, goal, sessionID, "exec-root-"+sessionID)
	if err != nil {
		return fmt.Errorf("store: discard unstarted research intent: %w", err)
	}
	return nil
}
