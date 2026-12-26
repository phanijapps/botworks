package store

import (
	"database/sql"
	"testing"
	"time"
)

func TestToolIntentAuditBindsAttemptAndSurvivesRestart(t *testing.T) {
	for _, mutation := range []string{"none", "message changed", "message deleted", "receipt deleted", "binding deleted", "message and receipt deleted", "all occurrence records deleted", "count changed", "marker deleted", "overlap", "reopen"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			s, root, attempt := rootMCPFixture(t)
			calls := `[{"id":"call","function":{"name":"search","arguments":"{}"}}]`
			if _, err := s.AppendToolIntent(Message{ID: "intent", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: calls}, attempt.AttemptID); err != nil {
				t.Fatal(err)
			}
			if mutation == "reopen" {
				path := s.Path()
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
				var err error
				s, err = Open(path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = s.Close() })
			}
			query := map[string]string{
				"message changed":                `UPDATE messages SET tool_calls='[]' WHERE id='intent'`,
				"message deleted":                `DELETE FROM messages WHERE id='intent'`,
				"receipt deleted":                `DELETE FROM tool_intent_receipts_v1 WHERE message_id='intent'`,
				"binding deleted":                `DELETE FROM tool_intent_bindings_v1 WHERE message_id='intent'`,
				"message and receipt deleted":    `DELETE FROM messages WHERE id='intent'; DELETE FROM tool_intent_receipts_v1 WHERE message_id='intent'`,
				"all occurrence records deleted": `DELETE FROM messages WHERE id='intent'; DELETE FROM tool_intent_receipts_v1 WHERE message_id='intent'; DELETE FROM tool_intent_bindings_v1 WHERE message_id='intent'`,
				"count changed":                  `UPDATE tool_intent_attempts_v1 SET intent_count=intent_count+1 WHERE session_id='research'`,
				"marker deleted":                 `DELETE FROM tool_intent_attempts_v1 WHERE attempt_id=?`,
			}[mutation]
			if query != "" {
				var err error
				if mutation == "marker deleted" {
					_, err = s.db.Exec(query, attempt.AttemptID)
				} else {
					_, err = s.db.Exec(query)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if mutation == "overlap" {
				goal, err := s.Append(Message{ID: "second-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "overlap"})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.SnapshotToolIntents(t.Context(), "research", attempt.AttemptID)
			if mutation == "none" || mutation == "reopen" {
				if err != nil || len(got) != 1 || got[0].MessageID != "intent" || got[0].Calls != calls {
					t.Fatalf("snapshot: %+v %v", got, err)
				}
			} else if err == nil {
				t.Fatalf("accepted %s", mutation)
			}
		})
	}
}

func TestToolIntentReceiptFailureRejectsMessage(t *testing.T) {
	t.Parallel()
	s, root, _ := rootMCPFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_intent BEFORE INSERT ON tool_intent_receipts_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "intent", SessionID: "research", ExecutionID: root, Role: "assistant", ToolCalls: `[{"id":"call"}]`}); err == nil {
		t.Fatal("message survived failed receipt")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE id='intent'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial intent persisted: %d %v", count, err)
	}
}

func TestToolIntentAuditRejectsLateChildFromPreviousAttempt(t *testing.T) {
	t.Parallel()
	s, root, first := rootMCPFixture(t)
	child, err := s.CreateAuditedChildExecution("research", root, "worker", root, first.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishGoalAttempt(first.AttemptID, "completed"); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "next-goal", SessionID: "research", ExecutionID: root, Role: "user", Content: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "late-child-intent", SessionID: "research", ExecutionID: child, Agent: "worker", Role: "assistant", ToolCalls: `[{"id":"call","function":{"name":"search","arguments":"{}"}}]`}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SnapshotToolIntents(t.Context(), "research", first.AttemptID); err == nil {
		t.Fatal("old attempt accepted late child activity")
	}
	if _, err = s.SnapshotToolIntents(t.Context(), "research", second); err == nil {
		t.Fatal("new attempt adopted old child activity")
	}
	if _, err = s.db.Exec(`DELETE FROM messages WHERE id='late-child-intent'`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SnapshotToolIntents(t.Context(), "research", first.AttemptID); err == nil {
		t.Fatal("old attempt ignored a late child tombstone")
	}
}

func TestToolIntentAuditRepairsPrematureTriggerOnLegacyMessages(t *testing.T) {
	t.Parallel()
	s, root, _ := rootMCPFixture(t)
	path := s.Path()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`DROP TRIGGER record_tool_intent_v2; ALTER TABLE messages DROP COLUMN agent; CREATE TRIGGER record_tool_intent_v1 AFTER INSERT ON messages BEGIN SELECT NEW.agent; END; PRAGMA user_version=25`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("repair and migration: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if _, err = reopened.Append(Message{ID: "after-upgrade", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: `[{"id":"call"}]`}); err != nil {
		t.Fatalf("trigger unavailable after migration: %v", err)
	}
}

func TestIntentTriggerMigrationWaitsForDatabaseWriter(t *testing.T) {
	t.Parallel()
	s, _, _ := rootMCPFixture(t)
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // cleanup if the test fails
	if _, err = tx.Exec(`UPDATE app_settings SET value=value WHERE 0`); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() { close(started); done <- migrateIntentTrigger(s.db) }()
	<-started
	select {
	case err := <-done:
		t.Fatalf("migration passed an active writer: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("migration did not finish after the writer released")
	}
}

func TestIntentCountMigrationDoesNotPromoteEarlierAttempts(t *testing.T) {
	t.Parallel()
	s, root, prior := rootMCPFixture(t)
	path := s.Path()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`DROP TRIGGER record_tool_intent_v2; ALTER TABLE tool_intent_attempts_v1 DROP COLUMN count_valid; ALTER TABLE tool_intent_attempts_v1 DROP COLUMN intent_count; PRAGMA user_version=28`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if _, err = reopened.SnapshotToolIntents(t.Context(), "research", prior.AttemptID); err == nil {
		t.Fatal("older attempt was promoted to counted coverage")
	}
	if err = reopened.FinishGoalAttempt(prior.AttemptID, "completed"); err != nil {
		t.Fatal(err)
	}
	goal, err := reopened.Append(Message{ID: "next", SessionID: "research", ExecutionID: root, Role: "user", Content: "next"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := reopened.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.AppendToolIntent(Message{ID: "new-intent", SessionID: "research", ExecutionID: root, Role: "assistant", Agent: "root", ToolCalls: `[{"id":"new"}]`}, attempt); err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.SnapshotToolIntents(t.Context(), "research", attempt); err != nil || len(got) != 1 {
		t.Fatalf("new counted attempt: %+v %v", got, err)
	}
}
