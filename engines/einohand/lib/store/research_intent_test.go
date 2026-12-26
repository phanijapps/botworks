package store

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"zbot/zh/domain"
)

func TestResearchIntentFirstClaimRestartAndClear(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "state.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnsureSession("research", "research"); err != nil {
		t.Fatal(err)
	}
	var won atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			yes, e := s.ClaimResearchIntent("research", "original goal")
			if e != nil {
				t.Error(e)
			}
			if yes {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("claim winners: %d", won.Load())
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	v, err := s.ResearchIntent("research")
	if err != nil || v == nil || v.Goal != "original goal" || v.Availability != "unavailable" {
		t.Fatalf("reopened: %+v %v", v, err)
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	v, err = s.ResearchIntent("research")
	if err != nil || v != nil {
		t.Fatalf("cleared: %+v %v", v, err)
	}
}

func TestOriginalAnalysisEventAndStateCommitTogether(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "atomic.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("atomic", "research")
	if err != nil {
		t.Fatal(err)
	}
	if won, err := s.ClaimResearchIntent("atomic", "original"); err != nil || !won {
		t.Fatalf("claim: %v %v", won, err)
	}
	ev := domain.TimelineEvent{ID: "analysis", SessionID: "atomic", ExecutionID: root, Kind: domain.EventAnalysisCompleted, IntentAnalysis: &domain.IntentAnalysisPayload{Status: domain.IntentStatusAnalyzed}}
	if err := s.AppendResearchAnalysis("wrong goal", ev); err == nil {
		t.Fatal("unattributed analysis accepted")
	}
	events, err := s.Events("atomic", "", 10)
	if err != nil || len(events) != 0 {
		t.Fatalf("event escaped failed transaction: %+v %v", events, err)
	}
	if err := s.AppendResearchAnalysis("original", ev); err != nil {
		t.Fatal(err)
	}
	events, err = s.Events("atomic", "", 10)
	state, stateErr := s.ResearchIntent("atomic")
	if err != nil || stateErr != nil || len(events) != 1 || state == nil || state.EventID != ev.ID || state.Availability != "available" {
		t.Fatalf("event and state diverged: %+v %+v %v %v", events, state, err, stateErr)
	}
}

func TestResearchIntentUpgradeFromVersionFour(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "legacy.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DROP TABLE research_intents`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`PRAGMA user_version=4`); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	var v int
	if err = s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != SchemaVersion {
		t.Fatalf("version: %d, %v", v, err)
	}
	if _, err = s.EnsureSession("research", "research"); err != nil {
		t.Fatal(err)
	}
	if won, err := s.ClaimResearchIntent("research", "original"); err != nil || !won {
		t.Fatalf("claim: %t, %v", won, err)
	}
}

func TestResearchIntentLegacyFirstGoalAndAnalysisProvenance(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "old-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "Original work"}); err != nil {
		t.Fatal(err)
	}
	owner, err := s.ClaimResearchIntent("research", "follow-up")
	if err != nil || owner {
		t.Fatalf("legacy owner=%t err=%v", owner, err)
	}
	v, err := s.ResearchIntent("research")
	if err != nil || v.Goal != "" || v.Availability != "ambiguous" {
		t.Fatalf("legacy: %+v %v", v, err)
	}
}

func TestResearchAnalysisRequiresDurableOriginalEvent(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "new.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err = s.EnsureSession("research", "research"); err != nil {
		t.Fatal(err)
	}
	if won, err := s.ClaimResearchIntent("research", "goal"); err != nil || !won {
		t.Fatalf("claim=%t %v", won, err)
	}
	ev := domain.TimelineEvent{ID: "event-1", SessionID: "research", ExecutionID: "analysis-1", Kind: domain.EventAnalysisCompleted, IntentAnalysis: &domain.IntentAnalysisPayload{Status: domain.IntentStatusAnalyzed, PrimaryIntent: "study"}}
	if err = s.CaptureResearchAnalysis("research", "goal", ev); err == nil {
		t.Fatal("unpersisted event should be rejected")
	}
	v, err := s.ResearchIntent("research")
	if err != nil || v.Availability != "unavailable" {
		t.Fatalf("unpersisted event: %+v %v", v, err)
	}
	if err = s.AppendEvent(Event{ID: ev.ID, SessionID: ev.SessionID, ExecutionID: ev.ExecutionID, Kind: string(ev.Kind), Payload: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err = s.CaptureResearchAnalysis("research", "other", ev); err == nil {
		t.Fatal("wrong goal should be rejected")
	}
	if err = s.CaptureResearchAnalysis("research", "goal", ev); err != nil {
		t.Fatal(err)
	}
	v, err = s.ResearchIntent("research")
	if err != nil || v.Availability != "available" || v.EventID != ev.ID || v.ExecutionID != ev.ExecutionID {
		t.Fatalf("saved: %+v %v", v, err)
	}
	ev.ID = "event-2"
	ev.IntentAnalysis.PrimaryIntent = "replace"
	if err = s.AppendEvent(Event{ID: ev.ID, SessionID: ev.SessionID, ExecutionID: ev.ExecutionID, Kind: string(ev.Kind), Payload: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err = s.CaptureResearchAnalysis("research", "goal", ev); err == nil {
		t.Fatal("replacement should be rejected")
	}
	v, err = s.ResearchIntent("research")
	if err != nil || v.EventID != "event-1" {
		t.Fatalf("replaced: %+v %v", v, err)
	}
}

func TestLegacyMissingFirstGoalDoesNotPromoteFollowUp(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "legacy-missing.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("legacy-missing", "research")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []Message{
		{ID: "first", SessionID: "legacy-missing", ExecutionID: root, Role: "user", Content: "original"},
		{ID: "later", SessionID: "legacy-missing", ExecutionID: root, Role: "user", Content: "follow-up"},
	} {
		if _, err = s.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.db.Exec(`DELETE FROM messages WHERE id='first'`); err != nil {
		t.Fatal(err)
	}
	if err = s.RecoverLegacyResearchIntent("legacy-missing"); err != nil {
		t.Fatal(err)
	}
	intent, err := s.ResearchIntent("legacy-missing")
	if err != nil || intent == nil || intent.Goal != "" || intent.Availability != "ambiguous" {
		t.Fatalf("unproven goal exposed: %+v %v", intent, err)
	}
	path := s.Path()
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if err = reopened.RecoverLegacyResearchIntent("legacy-missing"); err != nil {
		t.Fatal(err)
	}
	intent, err = reopened.ResearchIntent("legacy-missing")
	if err != nil || intent == nil || intent.Goal != "" || intent.Availability != "ambiguous" {
		t.Fatalf("restart exposed unproven goal: %+v %v", intent, err)
	}
}

func TestLegacyAnalysisWithoutMessagesDoesNotClaimFollowUp(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "legacy-empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("legacy-empty", "research")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AppendEvent(Event{ID: "old-analysis", SessionID: "legacy-empty", ExecutionID: root, Kind: string(domain.EventAnalysisBypassed), Payload: `{}`}); err != nil {
		t.Fatal(err)
	}
	owner, err := s.ClaimResearchIntent("legacy-empty", "later follow-up")
	if err != nil || owner {
		t.Fatalf("follow-up claimed as original: %t %v", owner, err)
	}
	intent, err := s.ResearchIntent("legacy-empty")
	if err != nil || intent == nil || intent.Goal != "" || intent.Availability != "ambiguous" {
		t.Fatalf("unproven purpose exposed: %+v %v", intent, err)
	}
}

func TestLegacyRetainedAttemptDoesNotClaimFollowUp(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "legacy-attempt.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.db.SetMaxOpenConns(1)
	root, err := s.EnsureSession("legacy-attempt", "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "old-goal", SessionID: "legacy-attempt", ExecutionID: root, Role: "user", Content: "original"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO goal_attempts (id, session_id, execution_id, goal_message_id, provider, model, status, start_seq, created_at) VALUES ('att-old', 'legacy-attempt', ?, ?, 'p', 'm', 'running', ?, ?)`, root, goal.ID, goal.Seq, now()); err != nil {
		t.Fatal(err)
	}
	// Simulate an older or externally modified database with an orphaned attempt.
	if _, err = s.db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DELETE FROM messages WHERE id='old-goal'`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		t.Fatal(err)
	}
	owner, err := s.ClaimResearchIntent("legacy-attempt", "later follow-up")
	if err != nil || owner {
		t.Fatalf("follow-up claimed as original: %t %v", owner, err)
	}
	intent, err := s.ResearchIntent("legacy-attempt")
	if err != nil || intent == nil || intent.Goal != "" || intent.Availability != "ambiguous" {
		t.Fatalf("unproven purpose exposed: %+v %v", intent, err)
	}
}

func TestRecoverLegacyOriginalAnalysisDoesNotPromoteLaterEvent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, first string
		want        string
	}{
		{"success then bypass", string(domain.EventAnalysisCompleted), "ambiguous"},
		{"bypass then success", string(domain.EventAnalysisBypassed), "ambiguous"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "legacy.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			root, err := s.EnsureSession("research", "research")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Append(Message{ID: "goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "original"}); err != nil {
				t.Fatal(err)
			}
			execID := insertLegacyAnalysisExecution(t, s, "research", "original")
			payload := `{"intent_analysis":{"status":"analyzed","primary_intent":"original-analysis"}}`
			first := Event{ID: "first", SessionID: "research", ExecutionID: execID, Kind: tc.first, Payload: payload, CreatedAt: "2020-01-01T00:00:00Z"}
			if err = s.AppendEvent(first); err != nil {
				t.Fatal(err)
			}
			later := Event{ID: "later", SessionID: "research", ExecutionID: execID, Kind: string(domain.EventAnalysisCompleted), Payload: payload}
			if tc.first == string(domain.EventAnalysisCompleted) {
				later.Kind = string(domain.EventAnalysisBypassed)
			}
			if err = s.AppendEvent(later); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if err = s.RecoverLegacyResearchIntent("research"); err != nil {
					t.Fatal(err)
				}
			}
			v, err := s.ResearchIntent("research")
			if err != nil || v == nil || v.Goal != "" || v.Availability != tc.want {
				t.Fatalf("recovered: %+v %v", v, err)
			}
			if v.EventID != "" {
				t.Fatalf("unlinked legacy event attributed: %+v", v)
			}
		})
	}
}

func TestRecoverLegacyDoesNotPromoteRepeatedGoalAnalysis(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "first-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "repeat"}); err != nil {
		t.Fatal(err)
	}
	execID := insertLegacyAnalysisExecution(t, s, "research", "repeat")
	payload := `{"intent_analysis":{"status":"analyzed","primary_intent":"later"}}`
	if err = s.AppendEvent(Event{ID: "later", SessionID: "research", ExecutionID: execID, Kind: string(domain.EventAnalysisCompleted), Payload: payload, CreatedAt: "2099-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err = s.RecoverLegacyResearchIntent("research"); err != nil {
		t.Fatal(err)
	}
	v, err := s.ResearchIntent("research")
	if err != nil || v == nil || v.Availability != "ambiguous" {
		t.Fatalf("late analysis promoted: %+v %v", v, err)
	}
}

func TestRecoverLegacyFailedFirstAttemptRepeatedGoalRemainsAmbiguous(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	oldExec := insertLegacyAnalysisExecution(t, s, "research", "same goal")
	payload := `{"intent_analysis":{"status":"analyzed","primary_intent":"failed-attempt"}}`
	if err = s.AppendEvent(Event{ID: "earlier", SessionID: "research", ExecutionID: oldExec, Kind: string(domain.EventAnalysisCompleted), Payload: payload, CreatedAt: "2020-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "first-persisted", SessionID: "research", ExecutionID: root, Role: "user", Content: "same goal"}); err != nil {
		t.Fatal(err)
	}
	if err = s.RecoverLegacyResearchIntent("research"); err != nil {
		t.Fatal(err)
	}
	v, err := s.ResearchIntent("research")
	if err != nil || v == nil || v.Availability != "ambiguous" || v.EventID != "" {
		t.Fatalf("unlinked prior attempt promoted: %+v %v", v, err)
	}
}

func TestConcurrentLegacyRecoveryDoesNotRewriteEvents(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root, err := s.EnsureSession("research", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "old", SessionID: "research", ExecutionID: root, Role: "user", Content: "original"}); err != nil {
		t.Fatal(err)
	}
	if err = s.AppendEvent(Event{ID: "old-event", SessionID: "research", Kind: string(domain.EventAnalysisBypassed), Payload: `{"reason":"old"}`}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.RecoverLegacyResearchIntent("research"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	v, err := s.ResearchIntent("research")
	if err != nil || v == nil || v.Goal != "" || v.Availability != "ambiguous" {
		t.Fatalf("recovery: %+v %v", v, err)
	}
	events, err := s.Events("research", "", 100)
	if err != nil || len(events) != 1 || events[0].ID != "old-event" || events[0].Payload != `{"reason":"old"}` {
		t.Fatalf("history changed: %+v %v", events, err)
	}
}

func TestDeletingResearchSessionRemovesOriginalIntent(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err = s.EnsureSession("research", "research"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimResearchIntent("research", "original"); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteWardSession("research"); err != nil {
		t.Fatal(err)
	}
	v, err := s.ResearchIntent("research")
	if err != nil || v != nil {
		t.Fatalf("intent survived deletion: %+v %v", v, err)
	}
}
