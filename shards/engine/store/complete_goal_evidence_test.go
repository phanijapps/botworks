package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCompleteGoalEvidenceFailsClosedOnOmission(t *testing.T) {
	for _, tc := range []struct {
		name       string
		count      int
		tool, view string
		readable   bool
		want       bool
		legacy     bool
	}{
		{"approved", 1, "karta_fetch_url", "approved source", true, true, false},
		{"legacy metadata", 1, "karta_fetch_url", "approved source", true, false, true},
		{"denied", 1, "karta_fetch_url", "blocked", false, false, false},
		{"unknown tool", 1, "shell", "opaque output", true, false, false},
		{"delegation summary", 1, "delegate_worker", `{"outcome":"SUCCEEDED"}`, true, false, false},
		{"other search", 1, "mcp_search", "possibly truncated", true, false, false},
		{"failed", 1, "karta_fetch_url", "error: unavailable", true, false, false},
		{"oversized", 1, "karta_fetch_url", strings.Repeat("x", 8193), true, false, false},
		{"too many", 33, "karta_fetch_url", "source", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			root, err := s.EnsureSession("s", "research")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.ClaimResearchIntent("s", "goal"); err != nil {
				t.Fatal(err)
			}
			goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
			if err != nil {
				t.Fatal(err)
			}
			attempt, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fp", false)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < tc.count; i++ {
				id := fmt.Sprintf("result-%d", i)
				callID := fmt.Sprintf("call-%d", i)
				args := `{"url":"https://example.invalid/"}`
				if tc.tool == "karta_fetch_url" && tc.readable && !tc.legacy {
					calls := fmt.Sprintf(`[{"id":%q,"function":{"name":"karta_fetch_url","arguments":%q}}]`, callID, args)
					if _, err := s.Append(Message{ID: "intent-" + id, SessionID: "s", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: calls}); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := s.Append(Message{ID: id, SessionID: "s", ExecutionID: root, Agent: "root", Role: "tool", ToolName: tc.tool, ToolCallID: callID, Content: "raw"}); err != nil {
					t.Fatal(err)
				}
				var err error
				if tc.readable && tc.tool == "karta_fetch_url" && !tc.legacy {
					err = s.SaveRootNativeFetch(t.Context(), id, "s", root, "root", attempt, args, tc.view, false, time.Now(), true)
				} else if tc.legacy {
					err = s.SaveApprovedSource(id, tc.view, time.Now(), true)
				} else {
					err = s.SaveDelegationView(id, tc.view, tc.readable)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.CompleteGoalEvidence(t.Context(), "s", root, attempt)
			if (err == nil) != tc.want {
				t.Fatalf("evidence=%+v err=%v", got, err)
			}
			if tc.want && (len(got) != 1 || got[0].Text != tc.view) {
				t.Fatalf("evidence=%+v", got)
			}
			if _, err := s.CompleteGoalEvidence(t.Context(), "foreign", root, attempt); !errors.Is(err, ErrIncompleteGoalEvidence) {
				t.Fatalf("foreign attempt: %v", err)
			}
		})
	}
}

func TestApprovedSourceMetadataIsAtomicAndFresh(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimResearchIntent("s", "goal"); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "goal", SessionID: "s", ExecutionID: root, Role: "user", Content: "goal"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	args := `{"url":"https://example.invalid/"}`
	calls := fmt.Sprintf(`[{"id":"fetch-call","function":{"name":"karta_fetch_url","arguments":%q}}]`, args)
	if _, err := s.Append(Message{ID: "fetch-intent", SessionID: "s", ExecutionID: root, Agent: "root", Role: "assistant", ToolCalls: calls}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "source", SessionID: "s", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call", Content: "raw"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`CREATE TRIGGER reject_metadata BEFORE INSERT ON source_reuse_metadata BEGIN SELECT RAISE(FAIL, 'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveApprovedSource("source", "approved", time.Now(), true); err == nil {
		t.Fatal("metadata failure accepted")
	}
	if _, found, err := s.DelegationView("source"); err != nil || found {
		t.Fatalf("partial projection persisted: found=%t err=%v", found, err)
	}
	if _, err := s.DB().Exec(`DROP TRIGGER reject_metadata`); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRootNativeFetch(t.Context(), "source", "s", root, "root", attempt, args, "approved", false, time.Now().Add(-SourceReuseTTL), true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteGoalEvidence(t.Context(), "s", root, attempt); !errors.Is(err, ErrIncompleteGoalEvidence) {
		t.Fatalf("stale evidence accepted: %v", err)
	}
}

func TestCompleteGoalEvidenceExcludesHistoricalSourcesAndDerivedText(t *testing.T) {
	t.Parallel()
	s, root, prior := rootMCPFixture(t)
	if _, err := s.Append(Message{ID: "old-source", SessionID: "research", ExecutionID: root, Role: "tool", ToolName: "karta_fetch_url", Content: "old raw"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveApprovedSource("old-source", "historical source", time.Now().Add(-time.Hour), true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "old-derived", SessionID: "research", ExecutionID: root, Role: "assistant", Content: "historical conclusion"}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishGoalAttempt(prior.AttemptID, "completed"); err != nil {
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
	args := `{"url":"https://example.invalid/"}`
	appendNativeFetchIntent(t, s, root, args)
	if _, err = s.Append(Message{ID: "fresh-source", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call", Content: "fresh raw"}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveRootNativeFetch(t.Context(), "fresh-source", "research", root, "root", attempt, args, "fresh source", false, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	evidence, err := s.CompleteGoalEvidence(t.Context(), "research", root, attempt)
	if !errors.Is(err, ErrIncompleteGoalEvidence) || len(evidence) != 0 {
		t.Fatalf("continuation was assessed without its original intent: %+v %v", evidence, err)
	}
}

func TestCompleteGoalEvidenceRejectsContinuationAfterUnpersistedFirstGoal(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "review-original.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("s", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimResearchIntent("s", "original: compare A and B"); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "followup", SessionID: "s", ExecutionID: root, Role: "user", Content: "summarize A"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := s.BeginGoalAttempt("s", root, goal.ID, "p", "m", goal.Seq, "fp", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteGoalEvidence(t.Context(), "s", root, attempt); !errors.Is(err, ErrIncompleteGoalEvidence) {
		t.Fatalf("continuation lost original purpose: %v", err)
	}
}
