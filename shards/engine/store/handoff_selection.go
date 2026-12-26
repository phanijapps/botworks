package store

import (
	"context"
	"fmt"
)

// FullHandoffSelections returns recorded selections only after checking the
// session-wide count and independent markers. A selection is a prospective
// disclosure record, not proof of current source or recipient authorization.
func (s *Store) FullHandoffSelections(ctx context.Context, sessionID, parentID string) ([]HandoffManifestReference, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read transaction
	refs, err := fullHandoffSelections(ctx, tx, sessionID, parentID)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return refs, nil
}

func fullHandoffSelections(ctx context.Context, db intentQueryer, sessionID, parentID string) ([]HandoffManifestReference, error) {
	if sessionID == "" || parentID == "" {
		return nil, fmt.Errorf("handoff selection boundary is unavailable")
	}
	var expected, count, markers, anchors int
	err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT count FROM delegation_full_selection_counts_v1 WHERE session_id=?),0),(SELECT COUNT(*) FROM delegation_full_selections_v1 WHERE session_id=?),(SELECT COUNT(*) FROM delegation_full_selection_markers_v1 WHERE session_id=?),(SELECT COUNT(*) FROM delegation_round_selection_v1 WHERE session_id=?)`, sessionID, sessionID, sessionID, sessionID).Scan(&expected, &count, &markers, &anchors)
	if err != nil || expected < 0 || expected > 128 || count != expected || markers != expected || anchors != expected {
		return nil, fmt.Errorf("handoff selection coverage is unavailable or changed")
	}
	var unmatched bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delegation_full_selections_v1 s LEFT JOIN delegation_full_selection_markers_v1 m ON m.message_id=s.message_id AND m.session_id=s.session_id AND m.parent_id=s.parent_id AND m.manifest_digest=s.manifest_digest LEFT JOIN delegation_round_selection_v1 a ON a.message_id=s.message_id AND a.session_id=s.session_id AND a.parent_id=s.parent_id AND a.manifest_digest=s.manifest_digest WHERE s.session_id=? AND (m.message_id IS NULL OR a.message_id IS NULL))`, sessionID).Scan(&unmatched)
	if err != nil || unmatched {
		return nil, fmt.Errorf("handoff selection marker is unavailable or changed")
	}
	rows, err := db.QueryContext(ctx, `SELECT s.message_id,s.manifest_digest FROM delegation_full_selections_v1 s JOIN delegation_full_selection_markers_v1 m ON m.message_id=s.message_id AND m.session_id=s.session_id AND m.parent_id=s.parent_id AND m.manifest_digest=s.manifest_digest WHERE s.session_id=? AND s.parent_id=? ORDER BY s.message_id LIMIT 129`, sessionID, parentID)
	if err != nil {
		return nil, err
	}
	type item struct{ id, digest string }
	var items []item
	for rows.Next() {
		var i item
		if err = rows.Scan(&i.id, &i.digest); err != nil {
			_ = rows.Close()
			return nil, err
		}
		items = append(items, i)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	var parentCount int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM delegation_full_selections_v1 WHERE session_id=? AND parent_id=?`, sessionID, parentID).Scan(&parentCount); err != nil || parentCount != len(items) {
		return nil, fmt.Errorf("handoff selection marker is unavailable or changed")
	}
	refs := make([]HandoffManifestReference, 0, len(items))
	for _, item := range items {
		ref, manifest, err := readHandoffManifest(ctx, db, sessionID, parentID, item.id)
		if err != nil || !manifest.RoundFinalized || ref.Digest != item.digest {
			return nil, fmt.Errorf("selected handoff evidence is unavailable or changed")
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

// RecordFullHandoffSelections persists the exact finalized candidates before
// a request may disclose them. Duplicate identical selections are idempotent.
func (s *Store) RecordFullHandoffSelections(ctx context.Context, sessionID, parentID string, refs []HandoffManifestReference) error {
	if len(refs) == 0 || len(refs) > 128 {
		return fmt.Errorf("handoff selections are invalid")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after failure
	existing, err := fullHandoffSelections(ctx, tx, sessionID, parentID)
	if err != nil {
		return err
	}
	byID := make(map[string]HandoffManifestReference, len(existing)+len(refs))
	for _, ref := range existing {
		byID[ref.Delegation.MessageID] = ref
	}
	for _, ref := range refs {
		id := ref.Delegation.MessageID
		if ref.Delegation.SessionID != sessionID || ref.Delegation.ParentID != parentID || id == "" {
			return fmt.Errorf("handoff selection belongs to another execution")
		}
		actual, manifest, err := readHandoffManifest(ctx, tx, sessionID, parentID, id)
		if err != nil || actual != ref || !manifest.RoundFinalized {
			return fmt.Errorf("handoff selection is unavailable or changed")
		}
		if old, ok := byID[id]; ok {
			if old != ref {
				return fmt.Errorf("handoff selection changed")
			}
			continue
		}
		if len(byID) >= 128 {
			return fmt.Errorf("too many handoff selections")
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO delegation_full_selections_v1(message_id,session_id,parent_id,manifest_digest) VALUES(?,?,?,?)`, id, sessionID, parentID, ref.Digest); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO delegation_full_selection_markers_v1(message_id,session_id,parent_id,manifest_digest) VALUES(?,?,?,?)`, id, sessionID, parentID, ref.Digest); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO delegation_round_selection_v1(message_id,session_id,parent_id,manifest_digest) VALUES(?,?,?,?)`, id, sessionID, parentID, ref.Digest); err != nil {
			return err
		}
		byID[id] = ref
	}
	return tx.Commit()
}
