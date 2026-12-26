package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"zbot/zh/domain"
)

// ApprovedViewVerifier is the host's domain.ExcerptVerifier. A ref names an
// approved projection: a tool-result row with a readable view in the
// caller's session and (for a child) execution. Every ordinary tool result
// now receives such a projection after PostToolUse settles, so this covers
// delegation results and ordinary results alike. An excerpt is accepted
// only when it is an exact substring of that approved view. Nothing else
// qualifies: raw rows, denied projections, other executions' results, and
// unknown refs all refuse.
type ApprovedViewVerifier struct {
	db *sql.DB
}

// NewApprovedViewVerifier binds the verifier to the store's database.
func (s *Store) NewApprovedViewVerifier() *ApprovedViewVerifier {
	return &ApprovedViewVerifier{db: s.db}
}

// VerifyExcerpt implements domain.ExcerptVerifier.
func (v *ApprovedViewVerifier) VerifyExcerpt(_ context.Context, a domain.Actor, ref, text string) (bool, error) {
	if ref == "" {
		return false, nil
	}
	// A child may only cite views in its own execution; the orchestrator
	// may cite any approved view in the session.
	q := `SELECT v.view FROM delegation_result_views v
	      JOIN messages m ON m.id = v.message_id
	      WHERE m.id = ? AND m.session_id = ? AND v.readable = 1`
	args := []any{ref, a.SessionID}
	if !a.Orchestrator && a.ExecutionID != "" {
		q += ` AND m.execution_id = ?`
		args = append(args, a.ExecutionID)
	}
	var view string
	err := v.db.QueryRow(q, args...).Scan(&view)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: verify excerpt: %w", err)
	}
	if text == "" {
		return true, nil // a bare ref that resolves to an approved view
	}
	return contains(view, text), nil
}

// contains reports whether needle is an exact substring of hay.
func contains(hay, needle string) bool {
	for i := 0; i+len(needle) <= len(hay); i++ {
		if hay[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
