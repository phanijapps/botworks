package store

import (
	"context"
	"fmt"
	"unicode/utf8"
)

// ControlEvidence is the exact approved output of a host-classified builtin.
// Its presence does not authorize disclosure to a recipient.
type ControlEvidence struct {
	MessageID string
	Text      string
	Failed    bool
}

// SnapshotControlEvidence reconstructs approved builtin outputs without
// executing the tools. The caller must still establish complete source and
// recipient coverage and revalidate policy and identities at model admission.
func (s *Store) SnapshotControlEvidence(ctx context.Context, sessionID, rootID string, roots []ControlHistoryReference, children []ChildControlHistoryReference) ([]ControlEvidence, error) {
	if sessionID == "" || rootID == "" || len(roots)+len(children) > 128 {
		return nil, fmt.Errorf("control evidence has an invalid boundary")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	seen := make(map[string]bool, len(roots)+len(children))
	var result []ControlEvidence
	read := func(ref ControlHistoryReference, readable bool) error {
		if ref.MessageID == "" || seen[ref.MessageID] || ref.Bytes < 0 || ref.Bytes > 8192 {
			return fmt.Errorf("control evidence repeats an occurrence or exceeds limits")
		}
		seen[ref.MessageID] = true
		var view string
		if err := tx.QueryRowContext(ctx, `SELECT view FROM delegation_result_views WHERE message_id=? AND rowid=? AND readable=? AND length(CAST(view AS BLOB))=?`, ref.MessageID, ref.RowID, readable, ref.Bytes).Scan(&view); err != nil || !utf8.ValidString(view) {
			return fmt.Errorf("control evidence view is unavailable or invalid")
		}
		result = append(result, ControlEvidence{MessageID: ref.MessageID, Text: view, Failed: !readable})
		return nil
	}
	for _, ref := range roots {
		if ref.SessionID != sessionID || ref.ExecutionID != rootID {
			return nil, fmt.Errorf("control evidence belongs to a different root")
		}
		if err := validateControlReference(ctx, tx, ref); err != nil {
			return nil, err
		}
		if err := read(ref, true); err != nil {
			return nil, err
		}
	}
	for _, item := range children {
		ref := item.Reference
		if ref.SessionID != sessionID || item.RootExecutionID != rootID {
			return nil, fmt.Errorf("control evidence belongs to a different root")
		}
		if err := validateChildControlReference(ctx, tx, item); err != nil {
			return nil, err
		}
		_, refusal := childControlClassTool(ref.Class)
		if err := read(ref, !refusal); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
