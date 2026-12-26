package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestEvidenceReviewAdmissionAndVerdictRecheckSources(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"view", "receipt", "call", "unknown tool", "steer", "rewritten goal", "ambiguous goal", "guard"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, err := Open(filepath.Join(t.TempDir(), "review.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			root, err := s.EnsureSession("research", "research")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.ClaimResearchIntent("research", "goal"); err != nil {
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
			if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "fetch-call", Content: "raw"}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveRootNativeFetch(t.Context(), "fetch", "research", root, "root", attempt, args, "approved", false, time.Now(), true); err != nil {
				t.Fatal(err)
			}
			evidence, err := s.CompleteGoalEvidence(t.Context(), "research", root, attempt)
			if err != nil || len(evidence) != 1 || evidence[0].NativeRef == nil {
				t.Fatalf("missing receipt: %+v %v", evidence, err)
			}
			instructions, err := s.CaptureReviewInstructions(t.Context(), "research", root, attempt)
			if err != nil {
				t.Fatal(err)
			}
			bound := false
			if err := s.WithEvidenceReviewAdmission(t.Context(), "research", root, attempt, evidence, instructions, func() error { bound = true; return nil }); err != nil || !bound {
				t.Fatalf("valid admission: %v", err)
			}
			query := `UPDATE delegation_result_views SET view='changed' WHERE message_id='fetch'`
			switch mutation {
			case "receipt":
				query = `DELETE FROM native_fetch_history_v1 WHERE message_id='fetch'`
			case "call":
				query = `UPDATE messages SET tool_calls=replace(tool_calls,'example.invalid','changed.invalid') WHERE execution_id=? AND role='assistant' AND tool_calls IS NOT NULL`
			case "unknown tool":
				query = ""
				if _, err = s.Append(Message{ID: "unknown", SessionID: "research", ExecutionID: root, Agent: "root", Role: "tool", ToolName: "shell", Content: "private"}); err != nil {
					t.Fatal(err)
				}
			case "steer":
				query = ""
				if _, err = s.Append(Message{ID: "steer", SessionID: "research", ExecutionID: root, Role: "user", Content: "also check the other requirement"}); err != nil {
					t.Fatal(err)
				}
			case "rewritten goal":
				query = ""
				if _, err = s.db.Exec(`UPDATE research_intents SET goal='changed' WHERE session_id='research'`); err != nil {
					t.Fatal(err)
				}
				if _, err = s.db.Exec(`UPDATE messages SET content='changed' WHERE id='goal'`); err != nil {
					t.Fatal(err)
				}
			case "ambiguous goal":
				query = `UPDATE research_intents SET analysis_availability='ambiguous' WHERE session_id='research'`
			case "guard":
				query = ""
			}
			if query != "" {
				if mutation == "call" {
					_, err = s.db.Exec(query, root)
				} else {
					_, err = s.db.Exec(query)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if mutation != "guard" {
				bound = false
				if err = s.WithEvidenceReviewAdmission(t.Context(), "research", root, attempt, evidence, instructions, func() error { bound = true; return nil }); err == nil || bound {
					t.Fatalf("changed %s admitted", mutation)
				}
			}
			event := Event{ID: "review-verdict", SessionID: "research", ExecutionID: root, Kind: "agent_step", Payload: `{}`}
			guard := func(prepare, commit func() error) error {
				if err := prepare(); err != nil {
					return err
				}
				if mutation == "guard" {
					return errors.New("ward changed")
				}
				return commit()
			}
			if err = s.CommitEvidenceReview(t.Context(), event, attempt, evidence, instructions, guard); err == nil {
				t.Fatalf("changed %s committed", mutation)
			}
			var count int
			if err = s.db.QueryRow(`SELECT COUNT(*) FROM timeline_events WHERE id='review-verdict'`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("verdict persisted: %d %v", count, err)
			}
		})
	}
}
