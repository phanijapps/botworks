package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"unicode/utf8"
)

// NativeEvidence is an exact, post-hook-approved fetch result and its
// occurrence identity. The identity is not permission to send the text to a
// model: callers must reauthorize the complete source and recipient closure
// under WithNativeSourceHistoryAdmission immediately before dispatch.
type NativeEvidence struct {
	MessageID string
	Text      string
}

// SnapshotNativeEvidence retrieves the complete approved text for known
// native sources in one database snapshot. It never fetches a URL or changes
// source age. Admission must later recheck these same references and policy.
func (s *Store) SnapshotNativeEvidence(ctx context.Context, sessionID, rootID string, roots []NativeFetchHistoryReference, children []ChildNativeFetchHistoryReference) ([]NativeEvidence, error) {
	if sessionID == "" || rootID == "" || len(roots)+len(children) > 128 {
		return nil, fmt.Errorf("native evidence has an invalid boundary")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup

	var result []NativeEvidence
	seen := make(map[string]bool, len(roots)+len(children))
	var total int64
	reserve := func(ref NativeFetchHistoryReference) error {
		if ref.MessageID == "" || seen[ref.MessageID] || ref.Bytes < 0 || ref.Bytes > 32*1024*1024 || total > 32*1024*1024-ref.Bytes {
			return fmt.Errorf("native evidence exceeds limits or repeats an occurrence")
		}
		seen[ref.MessageID] = true
		total += ref.Bytes
		return nil
	}
	read := func(ref NativeFetchHistoryReference) error {
		var view string
		if err := tx.QueryRowContext(ctx, `SELECT view FROM delegation_result_views WHERE message_id=? AND rowid=? AND readable=1 AND length(CAST(view AS BLOB))=?`, ref.MessageID, ref.RowID, ref.Bytes).Scan(&view); err != nil {
			return fmt.Errorf("native evidence view is unavailable")
		}
		digest := sha256.Sum256([]byte(view))
		if hex.EncodeToString(digest[:]) != ref.ViewDigest || !utf8.ValidString(view) {
			return fmt.Errorf("native evidence view changed or is invalid UTF-8")
		}
		result = append(result, NativeEvidence{MessageID: ref.MessageID, Text: view})
		return nil
	}
	for _, ref := range roots {
		if ref.SessionID != sessionID || ref.ExecutionID != rootID {
			return nil, fmt.Errorf("native evidence belongs to a different root")
		}
		if err := reserve(ref); err != nil {
			return nil, err
		}
		if err := validateNativeFetchReference(ctx, tx, ref); err != nil {
			return nil, err
		}
		if err := read(ref); err != nil {
			return nil, err
		}
	}
	for _, item := range children {
		if item.Reference.SessionID != sessionID || item.RootExecutionID != rootID {
			return nil, fmt.Errorf("native evidence belongs to a different root")
		}
		if err := reserve(item.Reference); err != nil {
			return nil, err
		}
		if err := validateChildNativeFetchReference(ctx, tx, item); err != nil {
			return nil, err
		}
		if err := read(item.Reference); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
