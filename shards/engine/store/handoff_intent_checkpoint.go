package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
)

// HandoffIntentCheckpoint pins the attempt's tool-call batches through a
// session sequence. It is not a source-closure or authorization proof.
type HandoffIntentCheckpoint struct {
	AttemptID  string
	ThroughSeq int64
	Intents    []HandoffIntentIdentity
}

// HandoffIntentIdentity identifies one tool-call batch without storing its arguments.
type HandoffIntentIdentity struct {
	MessageID, ExecutionID, Agent, Digest string
	Seq                                   int64
}

func intentIdentities(receipts []ToolIntentReceipt, through int64) []HandoffIntentIdentity {
	var result []HandoffIntentIdentity
	for _, receipt := range receipts {
		if receipt.Seq > through {
			continue
		}
		digest := sha256.Sum256([]byte(receipt.Calls))
		result = append(result, HandoffIntentIdentity{MessageID: receipt.MessageID, ExecutionID: receipt.ExecutionID, Agent: receipt.Agent, Seq: receipt.Seq, Digest: hex.EncodeToString(digest[:])})
	}
	return result
}

// SnapshotHandoffIntentCheckpoint captures the identities and boundary in one
// snapshot without copying private call arguments into a handoff candidate.
func (s *Store) SnapshotHandoffIntentCheckpoint(ctx context.Context, sessionID, attemptID string) (HandoffIntentCheckpoint, error) {
	if sessionID == "" || attemptID == "" {
		return HandoffIntentCheckpoint{}, fmt.Errorf("tool intent audit boundary is invalid")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return HandoffIntentCheckpoint{}, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	// Candidate capture is optional and must not repeatedly copy a large
	// session's tool-call arguments on every child completion.
	receipts, through, err := readToolIntents(ctx, tx, sessionID, attemptID, 256*1024)
	if err != nil {
		return HandoffIntentCheckpoint{}, err
	}
	if err = tx.Commit(); err != nil {
		return HandoffIntentCheckpoint{}, err
	}
	return HandoffIntentCheckpoint{AttemptID: attemptID, ThroughSeq: through, Intents: intentIdentities(receipts, through)}, nil
}

func validateHandoffIntentCheckpoint(ctx context.Context, db intentQueryer, sessionID, rootID string, expected HandoffIntentCheckpoint) error {
	if expected.AttemptID == "" || expected.ThroughSeq <= 0 || len(expected.Intents) > 1024 {
		return fmt.Errorf("handoff intent checkpoint is invalid")
	}
	var matchesRoot bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=?)`, expected.AttemptID, sessionID, rootID).Scan(&matchesRoot); err != nil || !matchesRoot {
		return fmt.Errorf("handoff intent checkpoint belongs to another root")
	}
	receipts, end, err := readToolIntents(ctx, db, sessionID, expected.AttemptID, 32*1024*1024)
	if err != nil || end < expected.ThroughSeq || !slices.Equal(intentIdentities(receipts, expected.ThroughSeq), expected.Intents) {
		return fmt.Errorf("handoff intent checkpoint changed or is unavailable")
	}
	return nil
}
