package store

import (
	"context"
	"testing"
	"time"

	"zbot/zh/domain"
)

func nativeFetchSnapshotFixture(t *testing.T) (*Store, string) {
	t.Helper()
	s, root, ref := rootMCPFixture(t)
	args := `{"url":"https://example.invalid"}`
	appendNativeFetchIntent(t, s, root, args)
	if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "karta_fetch_url", ToolCallID: "fetch-call"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRootNativeFetch(t.Context(), "fetch", "research", root, "root", ref.AttemptID, args, "source", false, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	return s, root
}

func TestNativeFetchAdmissionRechecksSnapshotUnderLease(t *testing.T) {
	t.Parallel()
	s, root := nativeFetchSnapshotFixture(t)
	refs, err := readNativeFetchSnapshot(t.Context(), s, root)
	if err != nil || len(refs) != 1 {
		t.Fatalf("snapshot: %+v %v", refs, err)
	}
	readers := []domain.Actor{{SessionID: "research", ExecutionID: root, Agent: "root"}}
	bound := false
	admit := func() error {
		return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{Roots: refs}, nil, false, refs[0].AttemptID, readers, nil, func() error { bound = true; return nil })
	}
	if err = admit(); err != nil || !bound {
		t.Fatalf("valid source not admitted: %v", err)
	}
	if _, err = s.db.Exec(`UPDATE delegation_result_views SET view='sourcE' WHERE message_id='fetch'`); err != nil {
		t.Fatal(err)
	}
	bound = false
	if err = admit(); err == nil || bound {
		t.Fatalf("changed source admitted: %v", err)
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if err = admit(); err == nil || bound {
		t.Fatalf("cleared source admitted: %v", err)
	}
}

func TestNativeFetchCoverageDetectsRemovedReceipt(t *testing.T) {
	t.Parallel()
	s, root := nativeFetchSnapshotFixture(t)
	rows, err := s.ExactRootWindow(t.Context(), "research", root, 100, 4096)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := readNativeFetchSnapshot(t.Context(), s, root)
	first, coverageErr := firstUnrecordedNativeFetch(t.Context(), s.db, "research", root, rows, refs)
	if err != nil || coverageErr != nil || first != 0 {
		t.Fatalf("valid receipt failed coverage: %v", err)
	}
	if _, err = s.db.Exec(`DELETE FROM native_fetch_history_v1 WHERE message_id='fetch'`); err != nil {
		t.Fatal(err)
	}
	refs, err = readNativeFetchSnapshot(t.Context(), s, root)
	first, coverageErr = firstUnrecordedNativeFetch(t.Context(), s.db, "research", root, rows, refs)
	if err != nil || coverageErr != nil || first <= 0 {
		t.Fatalf("missing receipt was not detected: %v", err)
	}
}

func TestNativeFetchAdmissionRequiresPriorRootCoverage(t *testing.T) {
	t.Parallel()
	s, root := nativeFetchSnapshotFixture(t)
	refs, err := readNativeFetchSnapshot(t.Context(), s, root)
	if err != nil || len(refs) != 1 {
		t.Fatalf("snapshot: %+v %v", refs, err)
	}
	if err = s.FinishGoalAttempt(refs[0].AttemptID, "completed"); err != nil {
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
	admit := func(sources []NativeFetchHistoryReference) error {
		return s.WithNativeSourceHistoryAdmission(t.Context(), nil, nil, nil, NativeSourceHistory{Roots: sources, VerifyRoot: true}, nil, false, attempt, readers, nil, func() error { bound = true; return nil })
	}
	if err = admit(refs); err != nil || !bound {
		t.Fatalf("complete history rejected: %v", err)
	}
	bound = false
	if err = admit(nil); err == nil || bound {
		t.Fatalf("omitted source admitted: %v", err)
	}
	if _, err = s.db.Exec(`DELETE FROM native_fetch_history_v1 WHERE message_id='fetch'`); err != nil {
		t.Fatal(err)
	}
	if err = admit(refs); err == nil || bound {
		t.Fatalf("deleted source admitted: %v", err)
	}
	if err = admit(nil); err == nil || bound {
		t.Fatalf("deleted and omitted source admitted: %v", err)
	}
}

func readNativeFetchSnapshot(ctx context.Context, s *Store, root string) ([]NativeFetchHistoryReference, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	return nativeFetchSnapshot(ctx, tx, "research", root)
}

func TestNativeFetchSnapshotRechecksExactReceipt(t *testing.T) {
	for _, tc := range []struct {
		name, mutation string
	}{
		{"view changed", `UPDATE delegation_result_views SET view='sourcE' WHERE message_id='fetch'`},
		{"view removed", `DELETE FROM delegation_result_views WHERE message_id='fetch'`},
		{"source policy changed", `UPDATE source_reuse_metadata SET reusable=0 WHERE message_id='fetch'`},
		{"source time changed", `UPDATE source_reuse_metadata SET fetched_at='2026-01-01T00:00:00Z' WHERE message_id='fetch'`},
		{"call changed", `UPDATE messages SET tool_calls=REPLACE(tool_calls,'example.invalid','changed.invalid') WHERE id='fetch-intent'`},
		{"call id changed", `UPDATE messages SET tool_call_id='other' WHERE id='fetch'`},
		{"unknown named identity", `UPDATE native_fetch_history_v1 SET source_named=-1 WHERE message_id='fetch'`},
		{"unknown source policy", `UPDATE native_fetch_history_v1 SET reusable=NULL WHERE message_id='fetch'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, root := nativeFetchSnapshotFixture(t)
			refs, err := readNativeFetchSnapshot(t.Context(), s, root)
			if err != nil || len(refs) != 1 {
				t.Fatalf("valid source: %+v %v", refs, err)
			}
			if _, err = s.db.Exec(tc.mutation); err != nil {
				t.Fatal(err)
			}
			if _, err = readNativeFetchSnapshot(t.Context(), s, root); err == nil {
				t.Fatal("changed source passed snapshot validation")
			}
			if err = validateNativeFetchReference(t.Context(), s.db, refs[0]); err == nil {
				t.Fatal("changed source passed admission validation")
			}
		})
	}
}
