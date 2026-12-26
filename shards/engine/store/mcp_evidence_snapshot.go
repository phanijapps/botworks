package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"unicode/utf8"
)

// MCPEvidence carries one exact post-hook projection, not permission to send
// it to a model. The caller must recheck the live MCP identity, the complete
// source closure and every recipient under the source admission lease.
type MCPEvidence struct {
	MessageID string
	Text      string
}

// SnapshotMCPEvidence reads approved projections for known root and child
// MCP occurrences in one database snapshot, without rerunning the tools.
func (s *Store) SnapshotMCPEvidence(ctx context.Context, sessionID, rootID string, roots []MCPHistoryReference, children []ChildMCPHistoryReference) ([]MCPEvidence, error) {
	if sessionID == "" || rootID == "" || len(roots)+len(children) > 128 {
		return nil, fmt.Errorf("MCP evidence has an invalid boundary")
	}
	seen := make(map[string]bool, len(roots)+len(children))
	var total int64
	reserve := func(r MCPHistoryReference) error {
		if r.MessageID == "" || r.SessionID != sessionID || seen[r.MessageID] || r.Bytes < 0 || r.Bytes > 32*1024*1024 || total > 32*1024*1024-r.Bytes {
			return fmt.Errorf("MCP evidence exceeds limits or has an invalid occurrence")
		}
		seen[r.MessageID] = true
		total += r.Bytes
		return nil
	}
	for _, r := range roots {
		if r.ExecutionID != rootID {
			return nil, fmt.Errorf("MCP evidence belongs to a different root")
		}
		if err := reserve(r); err != nil {
			return nil, err
		}
	}
	for _, item := range children {
		if item.RootExecutionID != rootID {
			return nil, fmt.Errorf("MCP evidence belongs to a different root")
		}
		if err := reserve(item.Reference); err != nil {
			return nil, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	if len(roots) != 0 {
		current, err := mcpRootSnapshot(ctx, tx, sessionID, rootID)
		if err != nil {
			return nil, err
		}
		for _, r := range roots {
			if !slices.Contains(current, r) {
				return nil, fmt.Errorf("MCP root evidence identity changed")
			}
		}
	}
	if len(children) != 0 {
		current, _, err := childMCPHistorySnapshot(ctx, tx, sessionID, rootID, 128, 32*1024*1024)
		if err != nil {
			return nil, err
		}
		for _, expected := range children {
			if !slices.ContainsFunc(current, func(actual ChildMCPHistoryReference) bool {
				return actual.Reference == expected.Reference && actual.RootExecutionID == expected.RootExecutionID && slices.Equal(actual.Origins, expected.Origins)
			}) {
				return nil, fmt.Errorf("MCP child evidence identity or ancestry changed")
			}
		}
	}
	result := make([]MCPEvidence, 0, len(roots)+len(children))
	read := func(r MCPHistoryReference) error {
		var view string
		if err := tx.QueryRowContext(ctx, `SELECT view FROM delegation_result_views WHERE message_id=? AND rowid=? AND readable=1 AND length(CAST(view AS BLOB))=?`, r.MessageID, r.RowID, r.Bytes).Scan(&view); err != nil {
			return fmt.Errorf("MCP evidence view is unavailable")
		}
		digest := sha256.Sum256([]byte(view))
		if hex.EncodeToString(digest[:]) != r.Digest || !utf8.ValidString(view) {
			return fmt.Errorf("MCP evidence view changed or is invalid UTF-8")
		}
		result = append(result, MCPEvidence{MessageID: r.MessageID, Text: view})
		return nil
	}
	for _, r := range roots {
		if err := read(r); err != nil {
			return nil, err
		}
	}
	for _, item := range children {
		if err := read(item.Reference); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
