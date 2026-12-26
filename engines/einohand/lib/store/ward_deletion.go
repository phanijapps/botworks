package store

import (
	"fmt"
)

const wardDeletionSQL = `
CREATE TABLE IF NOT EXISTS ward_deletions (
    ward TEXT PRIMARY KEY,
    vault_root TEXT NOT NULL,
    staged TEXT NOT NULL,
    committed INTEGER NOT NULL DEFAULT 0
);`

// WardDeletion records a recoverable ward removal. Staged is a single
// hidden name under VaultRoot, not an arbitrary filesystem path.
type WardDeletion struct {
	Ward, VaultRoot, Staged string
	Committed               bool
}

// BeginWardDeletion records intent before moving user data.
func (s *Store) BeginWardDeletion(d WardDeletion) error {
	_, err := s.db.Exec(`INSERT INTO ward_deletions (ward, vault_root, staged) VALUES (?, ?, ?)`, d.Ward, d.VaultRoot, d.Staged)
	if err != nil {
		return fmt.Errorf("store: start ward deletion: %w", err)
	}
	return nil
}

// WardDeletions lists operations that must be recovered before serving.
func (s *Store) WardDeletions() ([]WardDeletion, error) {
	rows, err := s.db.Query(`SELECT ward, vault_root, staged, committed FROM ward_deletions`)
	if err != nil {
		return nil, fmt.Errorf("store: list ward deletions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var result []WardDeletion
	for rows.Next() {
		var d WardDeletion
		if err := rows.Scan(&d.Ward, &d.VaultRoot, &d.Staged, &d.Committed); err != nil {
			return nil, fmt.Errorf("store: read ward deletion: %w", err)
		}
		result = append(result, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate ward deletions: %w", err)
	}
	return result, nil
}

// FinishWardDeletion removes the journal only after filesystem recovery.
func (s *Store) FinishWardDeletion(ward string) error {
	_, err := s.db.Exec(`DELETE FROM ward_deletions WHERE ward = ?`, ward)
	if err != nil {
		return fmt.Errorf("store: finish ward deletion: %w", err)
	}
	return nil
}

// CommitWardDeletion deletes the ward's session trees and commits the
// decision in the same transaction. Caller holds exclusive vault admission.
func (s *Store) CommitWardDeletion(ward string) ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("store: begin ward commit: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // preserve the transaction's first error
	rows, err := tx.Query(`SELECT id FROM sessions WHERE type = 'research' AND (ward = ? OR (id = ? AND COALESCE(ward, '') = ''))`, ward, "ward-"+ward)
	if err != nil {
		return nil, fmt.Errorf("store: select ward sessions: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: read ward session: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("store: list ward sessions: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("store: close ward sessions: %w", err)
	}
	for _, id := range ids {
		for _, stmt := range []string{
			`DELETE FROM compactions WHERE session_id = ?`, `DELETE FROM posts WHERE session_id = ?`,
			`DELETE FROM follows WHERE session_id = ?`, `DELETE FROM messages WHERE session_id = ?`,
			`DELETE FROM timeline_events WHERE session_id = ?`, `DELETE FROM executions WHERE session_id = ?`,
			`DELETE FROM sessions WHERE id = ?`,
		} {
			if _, err := tx.Exec(stmt, id); err != nil {
				return nil, fmt.Errorf("store: delete ward session: %w", err)
			}
		}
	}
	res, err := tx.Exec(`UPDATE ward_deletions SET committed = 1 WHERE ward = ? AND committed = 0`, ward)
	if err != nil {
		return nil, fmt.Errorf("store: commit ward decision: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return nil, fmt.Errorf("store: ward deletion journal missing or already committed")
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit ward deletion: %w", err)
	}
	return ids, nil
}
