package store

import (
	"fmt"
	"math"
)

// The transcript's backward page (web-replay-parity D-W3) — the messages
// the sync endpoint's forward page (store.Replay) cannot reach.

// Tail returns the `limit` rows with the greatest seq strictly below
// beforeSeq (0 = no lower bound — the last page), in ASCENDING order; a
// backward page (web-replay-parity D-W3).
func (s *Store) Tail(sessionID string, beforeSeq int64, limit int) ([]Message, error) {
	if beforeSeq <= 0 {
		beforeSeq = math.MaxInt64 // 0 = no lower bound: the last page
	}
	rows, err := s.db.Query(`SELECT id, session_id, execution_id, seq, role, content, COALESCE(agent, ''),
		COALESCE(reasoning, ''), COALESCE(tool_calls, ''), COALESCE(tool_call_id, ''), COALESCE(tool_name, ''),
		COALESCE(provider, ''), COALESCE(model, ''), prompt_tokens, completion_tokens, reasoning_tokens, cached_tokens, COALESCE(skills, ''), created_at, COALESCE(surface, ''), attachment_meta, submission_id, COALESCE(response_replay, '')
		FROM messages WHERE session_id = ? AND seq < ? ORDER BY seq DESC LIMIT ?`,
		sessionID, beforeSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("store: tail: %w", err)
	}
	page, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(page)-1; i < j; i, j = i+1, j-1 {
		page[i], page[j] = page[j], page[i] // ascending, like every other page
	}
	return page, nil
}

// HasRowsBelow reports whether the session has any message with seq lower
// than the given one (the backward page's `truncated`).
func (s *Store) HasRowsBelow(sessionID string, seq int64) (bool, error) {
	var exists int
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM messages WHERE session_id = ? AND seq < ?)`, sessionID, seq).Scan(&exists); err != nil {
		return false, fmt.Errorf("store: rows below: %w", err)
	}
	return exists == 1, nil
}
