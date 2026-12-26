package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// seedReviewEvidence builds the research session the review guard protects:
// one approved native fetch with a host receipt, a running attempt and the
// captured instructions, with the fetch recorded at fetchedAt. With
// wantEvidence false the fetch is expected to be too stale to collect.
func seedReviewEvidence(t *testing.T, fetchedAt time.Time, wantEvidence bool) (*Store, string, string, []SynthesisEvidence, ReviewInstructions) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "review.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimResearchIntent("research", "goal"); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("research", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	args := `{"url":"https://example.invalid/"}`
	appendNativeFetchIntent(t, s, root, args)
	if _, err = s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call", Content: "raw"}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveRootNativeFetch(t.Context(), "fetch", "research", root, "root", attempt, args, "approved", false, fetchedAt, true); err != nil {
		t.Fatal(err)
	}
	evidence, err := s.CompleteGoalEvidence(t.Context(), "research", root, attempt)
	if wantEvidence && (err != nil || len(evidence) != 1 || evidence[0].NativeRef == nil) {
		t.Fatalf("missing receipt: %+v %v", evidence, err)
	}
	if !wantEvidence && len(evidence) != 0 {
		t.Fatalf("stale source must not be collected: %+v", evidence)
	}
	instructions, err := s.CaptureReviewInstructions(t.Context(), "research", root, attempt)
	if err != nil {
		t.Fatal(err)
	}
	return s, root, attempt, evidence, instructions
}

func verdictEvent(id, root string) Event {
	return Event{ID: id, SessionID: "research", ExecutionID: root, Kind: "agent_step", Payload: `{}`}
}

// straightGuard prepares and commits under the caller's ward lease.
func straightGuard(prepare, commit func() error) error {
	if err := prepare(); err != nil {
		return err
	}
	return commit()
}

// A clean admission binds the provider; anything that changes the proof
// afterwards — the receipt withdrawn, the view rewritten, the attempt ended —
// must stop the verdict commit and leave no verdict on the record.
func TestEvidenceReviewRevokedAfterAdmissionRefusesVerdict(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"receipt withdrawn", "view rewritten", "attempt ended"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, root, attempt, evidence, instructions := seedReviewEvidence(t, time.Now(), true)
			bound := false
			if err := s.WithEvidenceReviewAdmission(t.Context(), "research", root, attempt, evidence, instructions, func() error { bound = true; return nil }); err != nil || !bound {
				t.Fatalf("clean admission must bind: %v", err)
			}
			var query string
			switch mutation {
			case "receipt withdrawn":
				query = `DELETE FROM native_fetch_history_v1 WHERE message_id='fetch'`
			case "view rewritten":
				query = `UPDATE delegation_result_views SET view='changed' WHERE message_id='fetch'`
			case "attempt ended":
				query = `UPDATE goal_attempts SET status='completed', end_seq=1 WHERE id='` + attempt + `'`
			}
			if _, err := s.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			if err := s.CommitEvidenceReview(t.Context(), verdictEvent("late-verdict", root), attempt, evidence, instructions, straightGuard); err == nil {
				t.Fatalf("verdict committed after the %s", mutation)
			}
			var count int
			if err := s.db.QueryRow(`SELECT count(*) FROM timeline_events WHERE id='late-verdict'`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("verdict persisted: %d %v", count, err)
			}
		})
	}
}

// A source already stale when evidence is collected is not evidence at all;
// evidence that expires between collection and admission is refused by the
// guard's own freshness recheck, at admission and again at commit. The clock
// is swapped instead of sleeping out the window: this test is sequential, and
// top-level parallel tests only start once sequential ones have finished.
func TestEvidenceReviewExpiredSourceRefusesAdmissionAndCommit(t *testing.T) {
	stale := time.Now().Add(-SourceReuseTTL - time.Second)
	if _, _, _, evidence, _ := seedReviewEvidence(t, stale, false); len(evidence) != 0 {
		t.Fatalf("stale source collected as evidence: %+v", evidence)
	}
	s, root, attempt, evidence, instructions := seedReviewEvidence(t, time.Now(), true)
	realNow := timeNow
	timeNow = func() time.Time { return evidence[0].FetchedAt.Add(SourceReuseTTL + time.Second) }
	defer func() { timeNow = realNow }()
	bound := false
	err := s.WithEvidenceReviewAdmission(t.Context(), "research", root, attempt, evidence, instructions, func() error { bound = true; return nil })
	if err == nil || bound || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired source admitted: %v", err)
	}
	if err = s.CommitEvidenceReview(t.Context(), verdictEvent("stale-verdict", root), attempt, evidence, instructions, straightGuard); err == nil {
		t.Fatal("verdict committed on an expired source")
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM timeline_events WHERE id='stale-verdict'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("verdict persisted: %d %v", count, err)
	}
}

// Two reviewers racing to commit for one attempt: exactly one verdict lands.
func TestEvidenceReviewConcurrentVerdictsCommitExactlyOne(t *testing.T) {
	t.Parallel()
	s, root, attempt, evidence, instructions := seedReviewEvidence(t, time.Now(), true)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = s.CommitEvidenceReview(t.Context(), verdictEvent("verdict-"+string(rune('a'+i)), root), attempt, evidence, instructions, straightGuard)
		}(i)
	}
	wg.Wait()
	var succeeded int
	for _, err := range errs {
		if err == nil {
			succeeded++
		} else if errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected cancellation: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("exactly one concurrent verdict must commit; got %d (%v)", succeeded, errs)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM timeline_events WHERE id LIKE 'verdict-%'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("persisted verdicts: %d %v", count, err)
	}
}
