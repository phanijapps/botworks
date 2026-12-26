package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"
)

// validateSynthesisSources rechecks the complete source occurrence inside the
// caller's SQLite transaction. Registry and ward policy are checked separately.
func validateSynthesisSources(ctx context.Context, db queryer, sessionID string, evidence []SynthesisEvidence) error {
	if len(evidence) == 0 || len(evidence) > 128 {
		return fmt.Errorf("synthesis: source provenance unavailable")
	}
	var attemptID string
	seen := make(map[string]bool, len(evidence))
	for _, item := range evidence {
		r := item.NativeRef
		if r == nil || item.ID == "" || seen[item.ID] || r.MessageID != item.ID || r.SessionID != sessionID || item.Tool != "karta_fetch_url" || !item.FreshSource(time.Now()) || !r.Reusable || r.FetchedAt != item.FetchedAt.UTC().Format(time.RFC3339Nano) || r.Bytes != int64(len(item.Text)) {
			return fmt.Errorf("synthesis: source provenance unavailable")
		}
		seen[item.ID] = true
		if attemptID == "" {
			attemptID = r.AttemptID
		}
		if r.AttemptID != attemptID {
			return fmt.Errorf("synthesis: mixed source attempts")
		}
		digest := sha256.Sum256([]byte(item.Text))
		if hex.EncodeToString(digest[:]) != r.ViewDigest {
			return fmt.Errorf("synthesis: source view changed")
		}
		if err := validateNativeFetchReference(ctx, db, *r); err != nil {
			return err
		}
	}
	var valid bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM goal_attempts a WHERE a.id=? AND a.session_id=? AND a.status IN ('failed','partial') AND a.end_seq IS NOT NULL AND a.rowid=(SELECT MAX(rowid) FROM goal_attempts WHERE session_id=a.session_id))`, attemptID, sessionID).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("synthesis: source attempt changed")
	}
	return nil
}

// timeNow is the freshness clock; tests swap it (sequentially) to prove what
// happens when evidence expires while a reviewer works.
var timeNow = time.Now

// checkSynthesisFreshness runs immediately before binding or commit.
func checkSynthesisFreshness(ctx context.Context, evidence []SynthesisEvidence) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	now := timeNow()
	for _, item := range evidence {
		if !item.FreshSource(now) {
			return fmt.Errorf("synthesis: source expired during admission")
		}
	}
	return nil
}

// WithSynthesisSourceAdmission prevents concurrent source mutations during the
// short model-binding step. It does not hold a lock across network inference.
func (s *Store) WithSynthesisSourceAdmission(ctx context.Context, sessionID string, evidence []SynthesisEvidence, bind func() error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err = conn.ExecContext(ctx, `PRAGMA busy_timeout=1000`); err != nil {
		return err
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA busy_timeout=5000`) }() //nolint:errcheck // restore pooled connection
	if _, err = conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`) }() //nolint:errcheck // release read lease
	if err = validateSynthesisSources(ctx, conn, sessionID, evidence); err != nil {
		return err
	}
	if err = bind(); err != nil {
		return err
	}
	return checkSynthesisFreshness(ctx, evidence)
}

// Compile-time check: SQLite transactions implement the shared query surface.
var _ queryer = (*sql.Tx)(nil)
