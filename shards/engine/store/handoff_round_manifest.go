package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrHandoffRoundPersistence identifies a failed attempt to save a finalized
// round. The engine must not continue on the assumption that it was saved.
var ErrHandoffRoundPersistence = errors.New("handoff round persistence failed")

// ErrHandoffRoundChanged means the occurrence or checkpoint changed between
// snapshot and finalization and cannot be treated as a complete handoff.
var ErrHandoffRoundChanged = errors.New("handoff round changed")

// FinalizeHandoffRound atomically pins a complete candidate for each sibling
// after their tool results have been recorded. This proves occurrence and
// intent pairing only; callers must still authorize sources and recipients.
// A finalized candidate cannot be replaced by a later round.
func (s *Store) FinalizeHandoffRound(ctx context.Context, refs []HandoffManifestReference, manifest HandoffEvidenceManifest) ([]HandoffManifestReference, error) {
	return s.FinalizeHandoffRoundWithProofs(ctx, refs, nil, manifest)
}

// FinalizeHandoffRoundWithProofs also binds previously finalized occurrences
// that are needed to explain this round's checkpoint. They are not rewritten.
func (s *Store) FinalizeHandoffRoundWithProofs(ctx context.Context, refs, prior []HandoffManifestReference, manifest HandoffEvidenceManifest) ([]HandoffManifestReference, error) {
	if len(refs) == 0 || len(refs) > 128 || manifest.Intents == nil || manifest.RoundFinalized {
		return nil, fmt.Errorf("%w: handoff round is missing occurrences or its checkpoint", ErrHandoffRoundChanged)
	}
	if err := validateHandoffManifest(manifest); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHandoffRoundChanged, err)
	}
	manifest.RoundFinalized = true
	data, err := json.Marshal(manifest)
	if err != nil || len(data) > delegationExactMaxBytes {
		return nil, ErrDelegationExactLimit
	}
	if len(data) > delegationExactMaxBytes/len(refs) {
		return nil, ErrDelegationExactLimit
	}
	digestBytes := sha256.Sum256(data)
	digest := hex.EncodeToString(digestBytes[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHandoffRoundPersistence, err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after failure
	if err := validateHandoffIntentCheckpoint(ctx, tx, manifest.Sources.SessionID, manifest.Sources.RootID, *manifest.Intents); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHandoffRoundChanged, err)
	}
	_, end, err := readToolIntents(ctx, tx, manifest.Sources.SessionID, manifest.Intents.AttemptID, 32*1024*1024)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHandoffRoundChanged, err)
	}
	if end != manifest.Intents.ThroughSeq {
		return nil, fmt.Errorf("%w: intent checkpoint changed", ErrHandoffRoundChanged)
	}
	if len(refs)+len(prior) > 128 {
		return nil, fmt.Errorf("%w: handoff round has too many occurrences", ErrHandoffRoundChanged)
	}
	siblings := make([]ExactDelegationReference, 0, len(refs)+len(prior))
	seen := make(map[string]bool, len(refs))
	for _, ref := range prior {
		id := ref.Delegation.MessageID
		if ref.Delegation.SessionID != manifest.Sources.SessionID || id == "" || seen[id] {
			return nil, fmt.Errorf("%w: prior handoff proof is invalid or repeated", ErrHandoffRoundChanged)
		}
		actual, saved, err := readHandoffManifest(ctx, tx, ref.Delegation.SessionID, ref.Delegation.ParentID, id)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("%w: %w", ErrHandoffRoundChanged, err)
		}
		if actual != ref || !saved.RoundFinalized {
			return nil, fmt.Errorf("%w: prior handoff proof is unavailable", ErrHandoffRoundChanged)
		}
		seen[id] = true
		siblings = append(siblings, ref.Delegation)
	}
	for _, ref := range refs {
		if ref.Delegation.SessionID != manifest.Sources.SessionID || ref.Delegation.ParentID == "" || seen[ref.Delegation.MessageID] {
			return nil, fmt.Errorf("%w: handoff round has invalid or repeated occurrences", ErrHandoffRoundChanged)
		}
		seen[ref.Delegation.MessageID] = true
		actual, _, err := readHandoffManifest(ctx, tx, ref.Delegation.SessionID, ref.Delegation.ParentID, ref.Delegation.MessageID)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("%w: %w", ErrHandoffRoundChanged, err)
		}
		if actual != ref {
			return nil, fmt.Errorf("%w: handoff candidate is unavailable", ErrHandoffRoundChanged)
		}
		siblings = append(siblings, ref.Delegation)
	}
	for _, ref := range refs {
		if err := validateHandoffKnownSources(ctx, tx, manifest.Sources.SessionID, ref.Delegation, manifest, siblings); err != nil {
			return nil, err
		}
	}
	final := make([]HandoffManifestReference, 0, len(refs))
	for _, ref := range refs {
		id := ref.Delegation.MessageID
		result, err := tx.ExecContext(ctx, `UPDATE delegation_evidence_manifests_v1 SET manifest=?,digest=? WHERE message_id=? AND digest=?`, string(data), digest, id, ref.Digest)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrHandoffRoundPersistence, err)
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return nil, fmt.Errorf("%w: handoff candidate changed during round completion", ErrHandoffRoundPersistence)
		}
		result, err = tx.ExecContext(ctx, `UPDATE delegation_evidence_presence_v1 SET digest=? WHERE message_id=? AND digest=?`, digest, id, ref.Digest)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrHandoffRoundPersistence, err)
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return nil, fmt.Errorf("%w: handoff marker changed during round completion", ErrHandoffRoundPersistence)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO delegation_round_manifest_v1(message_id,digest) VALUES(?,?)`, id, digest); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrHandoffRoundPersistence, err)
		}
		final = append(final, HandoffManifestReference{Delegation: ref.Delegation, Digest: digest, Bytes: int64(len(data))})
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHandoffRoundPersistence, err)
	}
	return final, nil
}
