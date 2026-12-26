package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

func readChildNativeSnapshot(ctx context.Context, s *Store, root string) ([]ChildNativeFetchHistoryReference, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	_, mcpNodes, err := childMCPHistorySnapshot(ctx, tx, "research", root, 128, 32*1024*1024)
	if err != nil {
		return nil, err
	}
	refs, _, err := childNativeFetchSnapshot(ctx, tx, "research", root, mcpNodes)
	return refs, err
}

func TestChildNativeAdmissionRechecksSourceUnderLease(t *testing.T) {
	t.Parallel()
	s, root, child, args := childNativeFetchFixture(t)
	if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "source", time.Now(), true); err != nil {
		t.Fatal(err)
	}
	refs, err := readChildNativeSnapshot(t.Context(), s, root)
	if err != nil || len(refs) != 1 {
		t.Fatalf("snapshot: %+v %v", refs, err)
	}
	readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
	bound := false
	admit := func() error {
		return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{Children: refs}, nil, false, child.AttemptID, readers, nil, func() error { bound = true; return nil })
	}
	if err = admit(); err != nil || !bound {
		t.Fatalf("valid child source rejected: %v", err)
	}
	if _, err = s.db.Exec(`UPDATE guarded_child_native_audits_v1 SET parent_id='other' WHERE execution_id=?`, child.ExecutionID); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatalf("changed child chain admitted: %v", err)
	}
}

func TestChildNativeAdmissionRejectsFinishedNewerAttempt(t *testing.T) {
	t.Parallel()
	s, root, child, args := childNativeFetchFixture(t)
	if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "source", time.Now(), true); err != nil {
		t.Fatal(err)
	}
	refs, err := readChildNativeSnapshot(t.Context(), s, root)
	if err != nil || len(refs) != 1 {
		t.Fatalf("snapshot: %+v %v", refs, err)
	}
	finishNewerAttempt(t, s, root)
	readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
	bound := false
	err = s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{Children: refs}, nil, false, child.AttemptID, readers, nil, func() error { bound = true; return nil })
	if err == nil || bound {
		t.Fatalf("superseded child source admitted: %v", err)
	}
}

func TestChildNativeAdmissionRequiresPriorCoverage(t *testing.T) {
	t.Parallel()
	s, root, child, args := childNativeFetchFixture(t)
	if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "source", time.Now(), true); err != nil {
		t.Fatal(err)
	}
	refs, err := readChildNativeSnapshot(t.Context(), s, root)
	if err != nil || len(refs) != 1 {
		t.Fatalf("snapshot: %+v %v", refs, err)
	}
	if err = s.FinishGoalAttempt(child.AttemptID, "completed"); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "new-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
	bound := false
	admit := func(sources []ChildNativeFetchHistoryReference) error {
		return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{Children: sources, VerifyChildren: true}, nil, false, attempt, readers, nil, func() error { bound = true; return nil })
	}
	if err = admit(refs); err != nil || !bound {
		t.Fatalf("complete child history rejected: %v", err)
	}
	bound = false
	if err = admit(nil); err == nil || bound {
		t.Fatalf("omitted child source admitted: %v", err)
	}
	if _, err = s.CreateGuardedChildExecution("research", root, "legacy"); err != nil {
		t.Fatal(err)
	}
	if err = admit(refs); err == nil || bound {
		t.Fatalf("new unmarked child escaped lease check: %v", err)
	}
}

func TestSourceAdmissionAppliesCombinedByteLimit(t *testing.T) {
	t.Parallel()
	s, root, _, _ := childNativeFetchFixture(t)
	feed := []FeedHistoryReference{{RowID: 1, Bytes: 1, Digest: strings.Repeat("a", 64)}}
	child := []ChildNativeFetchHistoryReference{{Reference: NativeFetchHistoryReference{Bytes: 32 * 1024 * 1024}}}
	readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
	bound := false
	err := s.WithNativeSourceHistoryAdmission(t.Context(), feed, nil, nil, NativeSourceHistory{Children: child}, nil, false, "attempt", readers, nil, func() error { bound = true; return nil })
	if err == nil || !strings.Contains(err.Error(), "memory limits") || bound {
		t.Fatalf("combined source limit was not enforced: %v", err)
	}
}

func TestChildNativeSnapshotRechecksSourceAndChain(t *testing.T) {
	for _, tc := range []struct{ name, mutation string }{
		{"view", `UPDATE delegation_result_views SET view='sourcE' WHERE message_id='fetch'`},
		{"metadata", `UPDATE source_reuse_metadata SET reusable=0 WHERE message_id='fetch'`},
		{"arguments", `UPDATE messages SET tool_calls=REPLACE(tool_calls,'example.invalid','changed.invalid') WHERE id='fetch-intent'`},
		{"child marker", `DELETE FROM guarded_child_native_audits_v1 WHERE execution_id=(SELECT execution_id FROM guarded_child_native_fetch_v1 WHERE message_id='fetch')`},
		{"child parent", `UPDATE guarded_child_native_audits_v1 SET parent_id='wrong' WHERE execution_id=(SELECT execution_id FROM guarded_child_native_fetch_v1 WHERE message_id='fetch')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, root, child, args := childNativeFetchFixture(t)
			if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "source", time.Now(), true); err != nil {
				t.Fatal(err)
			}
			refs, err := readChildNativeSnapshot(t.Context(), s, root)
			if err != nil || len(refs) != 1 || len(refs[0].Origins) != 1 || refs[0].Origins[0].ExecutionID != child.ExecutionID {
				t.Fatalf("valid source: %+v %v", refs, err)
			}
			if _, err = s.db.Exec(tc.mutation); err != nil {
				t.Fatal(err)
			}
			if _, err = readChildNativeSnapshot(t.Context(), s, root); err == nil {
				t.Fatal("changed source passed snapshot")
			}
			if err = validateChildNativeFetchReference(t.Context(), s.db, refs[0]); err == nil {
				t.Fatal("changed source passed admission validation")
			}
		})
	}
}

func TestExactRootSnapshotIncludesChildNativeCoverage(t *testing.T) {
	t.Parallel()
	s, root, child, args := childNativeFetchFixture(t)
	if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "source", time.Now(), true); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.ExactRootSnapshotWithNative(t.Context(), "research", root, 100, 4096)
	if err != nil || len(snapshot.ChildNativeSources) != 1 || snapshot.ChildNativeCoverage.Unmarked || snapshot.ChildNativeCoverage.FirstUnrecordedSeq != 0 {
		t.Fatalf("child native coverage: %+v %v", snapshot, err)
	}
	if _, err = s.db.Exec(`DELETE FROM guarded_child_native_fetch_v1 WHERE message_id='fetch'`); err != nil {
		t.Fatal(err)
	}
	snapshot, err = s.ExactRootSnapshotWithNative(t.Context(), "research", root, 100, 4096)
	if err != nil || snapshot.ChildNativeCoverage.FirstUnrecordedSeq <= 0 {
		t.Fatalf("missing child receipt: %+v %v", snapshot.ChildNativeCoverage, err)
	}
}
