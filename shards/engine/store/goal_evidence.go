package store

import (
	"context"
	"fmt"
	"strings"
)

// GoalEvidence lists bounded approved root projections from one active turn.
// It never exposes raw audit rows or private child transcripts.
func (s *Store) GoalEvidence(ctx context.Context, sessionID, executionID, attemptID string) ([]SynthesisEvidence, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, COALESCE(m.tool_name,''), substr(v.view,1,8192), v.readable
		FROM goal_attempts a JOIN messages m ON m.session_id = a.session_id AND m.execution_id = a.execution_id AND m.seq > a.start_seq
		JOIN delegation_result_views v ON v.message_id = m.id
		WHERE a.id = ? AND a.session_id = ? AND a.execution_id = ? AND a.status = 'running' AND m.role = 'tool'
		ORDER BY m.seq DESC LIMIT 128`, attemptID, sessionID, executionID)
	if err != nil {
		return nil, fmt.Errorf("store: goal evidence: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SynthesisEvidence
	for rows.Next() {
		var e SynthesisEvidence
		var readable bool
		if err := rows.Scan(&e.ID, &e.Tool, &e.Text, &readable); err != nil {
			return nil, err
		}
		if !goalEvidenceToolClass(e.Tool) || !approvedSynthesisView(e.Tool, e.Text, readable) || strings.TrimSpace(e.Text) == "" {
			continue
		}
		out = append(out, e)
		if len(out) == 32 {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func goalEvidenceToolClass(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, "delegate_") || name == "karta_fetch_url" || strings.Contains(name, "search") || strings.Contains(name, "fetch") || strings.Contains(name, "browser") || strings.HasPrefix(name, "read")
}
