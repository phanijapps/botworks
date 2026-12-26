package store

import (
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestHistoricalNativeFetchRemainsAvailableAsContext(t *testing.T) {
	for _, childSource := range []bool{false, true} {
		t.Run(map[bool]string{false: "root", true: "child"}[childSource], func(t *testing.T) {
			t.Parallel()
			var s *Store
			var root, priorAttempt string
			var rootRefs []NativeFetchHistoryReference
			var childRefs []ChildNativeFetchHistoryReference
			if childSource {
				var child MCPHistoryReference
				var args string
				s, root, child, args = childNativeFetchFixture(t)
				if err := s.SaveChildNativeFetch(t.Context(), "fetch", "research", root, child.ExecutionID, child.Agent, child.AttemptID, args, "source", time.Now(), true); err != nil {
					t.Fatal(err)
				}
				var err error
				childRefs, err = readChildNativeSnapshot(t.Context(), s, root)
				if err != nil || len(childRefs) != 1 {
					t.Fatalf("child snapshot: %+v %v", childRefs, err)
				}
				priorAttempt = child.AttemptID
			} else {
				s, root = nativeFetchSnapshotFixture(t)
				var err error
				rootRefs, err = readNativeFetchSnapshot(t.Context(), s, root)
				if err != nil || len(rootRefs) != 1 {
					t.Fatalf("root snapshot: %+v %v", rootRefs, err)
				}
				priorAttempt = rootRefs[0].AttemptID
			}
			if err := s.FinishGoalAttempt(priorAttempt, "completed"); err != nil {
				t.Fatal(err)
			}
			goal, err := s.Append(Message{ID: "continue-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "continue"})
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
			if err != nil {
				t.Fatal(err)
			}
			fetched := ""
			if childSource {
				fetched = childRefs[0].Reference.FetchedAt
			} else {
				fetched = rootRefs[0].FetchedAt
			}
			at, err := time.Parse(time.RFC3339Nano, fetched)
			if err != nil {
				t.Fatal(err)
			}
			conn, err := s.db.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			if _, err = conn.ExecContext(t.Context(), `BEGIN IMMEDIATE`); err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = conn.ExecContext(t.Context(), `ROLLBACK`) }() //nolint:errcheck // cleanup
			reader := domain.Actor{SessionID: "research", ExecutionID: root, Agent: "root"}
			check := func(now time.Time) error {
				if childSource {
					return validateChildNativeFetchAdmissionAt(t.Context(), conn, reader, attempt, childRefs, false, now)
				}
				return validateNativeFetchAdmissionAt(t.Context(), conn, reader, attempt, rootRefs, false, now)
			}
			if err = check(at.Add(SourceReuseTTL - time.Nanosecond)); err != nil {
				t.Fatalf("fresh source rejected: %v", err)
			}
			if err = check(at.Add(SourceReuseTTL)); err != nil {
				t.Fatalf("historical source expired as context: %v", err)
			}
			if err = check(at.Add(-time.Nanosecond)); err == nil {
				t.Fatal("future-dated source was accepted")
			}
		})
	}
}

func TestHistoricalNativeFetchRejectsFutureTimeOnly(t *testing.T) {
	now := time.Now().UTC()
	ref := NativeFetchHistoryReference{FetchedAt: now.Add(-time.Hour).Format(time.RFC3339Nano), Reusable: true}
	if !nativeFetchHistoricalAllowed(ref, now) {
		t.Fatal("old authorized context rejected")
	}
	// Reuse eligibility is a review/retry freshness concern, not history admission.
	ref.Reusable = false
	if !nativeFetchHistoricalAllowed(ref, now) {
		t.Fatal("non-reusable source rejected as history")
	}
	ref.Reusable = true
	ref.Reusable = true
	ref.FetchedAt = now.Add(time.Second).Format(time.RFC3339Nano)
	if nativeFetchHistoricalAllowed(ref, now) {
		t.Fatal("future source accepted")
	}
}
