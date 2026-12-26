package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"unicode/utf8"
)

// HandoffEvidenceManifest is a candidate set of sources and exact approved
// views. It is not proof that the set is complete or currently authorized.
type HandoffEvidenceManifest struct {
	Sources HandoffEvidenceSources
	Views   []HandoffEvidenceView
	Intents *HandoffIntentCheckpoint
	// RoundFinalized requires the independent round marker on every read.
	RoundFinalized bool
}

// HandoffManifestReference pins the stored candidate and its handoff. It is
// an identity for revalidation, not proof of complete dependencies.
type HandoffManifestReference struct {
	Delegation ExactDelegationReference
	Digest     string
	Bytes      int64
}

func validateHandoffManifest(m HandoffEvidenceManifest) error {
	if m.Sources.SessionID == "" || m.Sources.RootID == "" || len(m.Views) > 128 {
		return fmt.Errorf("handoff manifest has an invalid boundary")
	}
	if err := validateManifestMetadata(reflect.ValueOf(m.Sources)); err != nil {
		return err
	}
	seenProofs := make(map[string]bool, len(m.Sources.Proofs))
	if len(m.Sources.Proofs) > 128 {
		return fmt.Errorf("handoff has too many delegation proofs")
	}
	for _, ref := range m.Sources.Proofs {
		if ref.MessageID == "" || ref.SessionID != m.Sources.SessionID || seenProofs[ref.MessageID] {
			return fmt.Errorf("handoff has invalid delegation proofs")
		}
		seenProofs[ref.MessageID] = true
	}
	if m.Intents != nil {
		if err := validateManifestMetadata(reflect.ValueOf(*m.Intents)); err != nil {
			return err
		}
		if m.Intents.AttemptID == "" || m.Intents.ThroughSeq <= 0 || len(m.Intents.Intents) > 1024 {
			return fmt.Errorf("handoff intent checkpoint is invalid")
		}
		var previous int64
		for _, item := range m.Intents.Intents {
			if item.MessageID == "" || item.ExecutionID == "" || len(item.Digest) != 64 || item.Seq <= previous || item.Seq > m.Intents.ThroughSeq {
				return fmt.Errorf("handoff intent identity is invalid")
			}
			previous = item.Seq
		}
	}
	type expected struct {
		kind, digest string
		bytes        int64
		failed       bool
	}
	want := make(map[string]expected)
	add := func(id, kind, digest string, size int64, failed bool) error {
		if id == "" || want[id].kind != "" || len(want) >= 128 || len(digest) != 64 || size < 0 || size > delegationExactMaxBytes {
			return fmt.Errorf("handoff manifest repeats or exceeds source identities")
		}
		want[id] = expected{kind: kind, digest: digest, bytes: size, failed: failed}
		return nil
	}
	for _, ref := range m.Sources.NativeRoots {
		if err := add(ref.MessageID, "native", ref.ViewDigest, ref.Bytes, false); err != nil {
			return err
		}
	}
	for _, item := range m.Sources.NativeChildren {
		if err := add(item.Reference.MessageID, "native", item.Reference.ViewDigest, item.Reference.Bytes, false); err != nil {
			return err
		}
	}
	for _, ref := range m.Sources.MCPRoots {
		if err := add(ref.MessageID, "mcp", ref.Digest, ref.Bytes, false); err != nil {
			return err
		}
	}
	for _, item := range m.Sources.MCPChildren {
		if err := add(item.Reference.MessageID, "mcp", item.Reference.Digest, item.Reference.Bytes, false); err != nil {
			return err
		}
	}
	for _, ref := range m.Sources.Controls {
		if err := add(ref.MessageID, "control", ref.ViewDigest, ref.Bytes, false); err != nil {
			return err
		}
	}
	for _, item := range m.Sources.ChildControls {
		_, failed := childControlClassTool(item.Reference.Class)
		if err := add(item.Reference.MessageID, "control", item.Reference.ViewDigest, item.Reference.Bytes, failed); err != nil {
			return err
		}
	}
	for _, ref := range m.Sources.Delegations {
		if err := add(ref.MessageID, "delegation", ref.Digest, ref.Bytes, false); err != nil {
			return err
		}
	}
	for _, item := range m.Sources.WardReads {
		if err := add(item.Reference.MessageID, "ward_read", item.Reference.ViewDigest, item.Reference.Bytes, item.Reference.Failed); err != nil {
			return err
		}
	}
	for _, ref := range m.Sources.Feeds {
		if err := add(ref.MessageID, "feed", ref.Digest, ref.Bytes, false); err != nil {
			return err
		}
	}
	if len(want) != len(m.Views) {
		return fmt.Errorf("handoff manifest source views are incomplete")
	}
	var total int64
	for _, view := range m.Views {
		expect, ok := want[view.MessageID]
		if !ok || expect.bytes != int64(len(view.Text)) || expect.kind != view.Kind || expect.failed != view.Failed || int64(len(view.Text)) > delegationExactMaxBytes-total || !utf8.ValidString(view.Text) {
			return fmt.Errorf("handoff manifest source view is invalid")
		}
		digest := sha256.Sum256([]byte(view.Text))
		if expect.digest != hex.EncodeToString(digest[:]) {
			return fmt.Errorf("handoff manifest source view is invalid")
		}
		total += int64(len(view.Text))
		delete(want, view.MessageID)
	}
	return nil
}

// Bound nested reference and actor metadata before JSON encoding. Evidence
// text has its own separate 32 MiB bound in validateHandoffManifest.
func validateManifestMetadata(root reflect.Value) error {
	remainingBytes, remainingValues := 1024*1024, 20000
	var visit func(reflect.Value) error
	visit = func(value reflect.Value) error {
		remainingValues--
		if remainingValues < 0 {
			return fmt.Errorf("handoff manifest metadata exceeds safety limits")
		}
		switch value.Kind() {
		case reflect.String:
			n := value.Len()
			if n > 65536 || n > remainingBytes || !utf8.ValidString(value.String()) {
				return fmt.Errorf("handoff manifest metadata exceeds safety limits")
			}
			remainingBytes -= n
		case reflect.Struct:
			for i := 0; i < value.NumField(); i++ {
				if err := visit(value.Field(i)); err != nil {
					return err
				}
			}
		case reflect.Slice, reflect.Array:
			if value.Len() > remainingValues {
				return fmt.Errorf("handoff manifest metadata exceeds safety limits")
			}
			for i := 0; i < value.Len(); i++ {
				if err := visit(value.Index(i)); err != nil {
					return err
				}
			}
		case reflect.Pointer, reflect.Interface, reflect.Map:
			return fmt.Errorf("handoff manifest metadata has an unsupported shape")
		}
		return nil
	}
	return visit(root)
}

func saveHandoffEvidenceManifest(tx *sql.Tx, id, sessionID string, manifest HandoffEvidenceManifest) error {
	if manifest.RoundFinalized {
		return fmt.Errorf("handoff candidate cannot be pre-finalized")
	}
	if err := validateHandoffManifest(manifest); err != nil {
		return err
	}
	if manifest.Sources.SessionID != sessionID {
		return fmt.Errorf("handoff manifest belongs to another session")
	}
	var validRoot bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM executions WHERE id=? AND session_id=? AND parent_id IS NULL AND delegation='root')`, manifest.Sources.RootID, sessionID).Scan(&validRoot); err != nil || !validRoot {
		return fmt.Errorf("handoff manifest root is unavailable")
	}
	data, err := json.Marshal(manifest)
	if err != nil || len(data) > delegationExactMaxBytes {
		return ErrDelegationExactLimit
	}
	hash := sha256.Sum256(data)
	digest := hex.EncodeToString(hash[:])
	if _, err = tx.Exec(`INSERT INTO delegation_evidence_manifests_v1(message_id,manifest,digest) VALUES(?,?,?)`, id, string(data), digest); err != nil {
		return fmt.Errorf("store: save handoff evidence manifest: %w", err)
	}
	if _, err = tx.Exec(`INSERT INTO delegation_evidence_presence_v1(message_id,digest) VALUES(?,?)`, id, digest); err != nil {
		return fmt.Errorf("store: save handoff evidence marker: %w", err)
	}
	return nil
}

// SnapshotHandoffManifest loads a marked candidate manifest with its exact
// handoff. Its source identities and current policy must still be checked at
// admission, and the candidate set must independently be proven complete.
func (s *Store) SnapshotHandoffManifest(ctx context.Context, sessionID, parentID, messageID string) (HandoffManifestReference, HandoffEvidenceManifest, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return HandoffManifestReference{}, HandoffEvidenceManifest{}, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	ref, manifest, err := readHandoffManifest(ctx, tx, sessionID, parentID, messageID)
	if err != nil {
		return HandoffManifestReference{}, HandoffEvidenceManifest{}, err
	}
	if err = tx.Commit(); err != nil {
		return HandoffManifestReference{}, HandoffEvidenceManifest{}, err
	}
	return ref, manifest, nil
}

// HandoffEvidenceCaptured reports whether a complete handoff ever had its
// evidence manifest recorded. The independent presence marker is written in
// the same transaction as the manifest, so no marker means the manifest was
// never captured (a capture-failed save) -- distinct from a marker whose
// manifest later went missing or changed.
func (s *Store) HandoffEvidenceCaptured(ctx context.Context, messageID string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delegation_evidence_presence_v1 WHERE message_id=?)`, messageID).Scan(&exists)
	return exists, err
}

func readHandoffManifest(ctx context.Context, db queryer, sessionID, parentID, messageID string) (HandoffManifestReference, HandoffEvidenceManifest, error) {
	exact, _, err := readExactDelegation(ctx, db, sessionID, parentID, messageID)
	if err != nil {
		return HandoffManifestReference{}, HandoffEvidenceManifest{}, err
	}
	var data, digest, marker string
	var roundDigest sql.NullString
	err = db.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(m.manifest AS BLOB))<=? THEN m.manifest ELSE '' END,CASE WHEN length(CAST(m.digest AS BLOB))=64 THEN m.digest ELSE '' END,CASE WHEN length(CAST(p.digest AS BLOB))=64 THEN p.digest ELSE '' END,CASE WHEN r.message_id IS NULL THEN NULL WHEN length(CAST(r.digest AS BLOB))=64 THEN r.digest ELSE '' END FROM delegation_evidence_manifests_v1 m JOIN delegation_evidence_presence_v1 p ON p.message_id=m.message_id LEFT JOIN delegation_round_manifest_v1 r ON r.message_id=m.message_id WHERE m.message_id=?`, delegationExactMaxBytes, messageID).Scan(&data, &digest, &marker, &roundDigest)
	hash := sha256.Sum256([]byte(data))
	var manifest HandoffEvidenceManifest
	if err != nil || digest != marker || (roundDigest.Valid && roundDigest.String != digest) || digest != hex.EncodeToString(hash[:]) || json.Unmarshal([]byte(data), &manifest) != nil || manifest.RoundFinalized != roundDigest.Valid || validateHandoffManifest(manifest) != nil || manifest.Sources.SessionID != sessionID {
		return HandoffManifestReference{}, HandoffEvidenceManifest{}, fmt.Errorf("handoff evidence manifest is unavailable or changed")
	}
	return HandoffManifestReference{Delegation: exact, Digest: digest, Bytes: int64(len(data))}, manifest, nil
}
