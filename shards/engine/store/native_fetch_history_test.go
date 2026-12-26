package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeFetchNamedMigrationDoesNotGuessOldIdentity(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnsureSession("research", "research"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DROP TABLE native_fetch_history_v1; CREATE TABLE native_fetch_history_v1(message_id TEXT PRIMARY KEY,session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,execution_id TEXT NOT NULL,agent TEXT NOT NULL,attempt_id TEXT NOT NULL,args_digest TEXT NOT NULL,view_rowid INTEGER NOT NULL,view_bytes INTEGER NOT NULL,view_digest TEXT NOT NULL); INSERT INTO native_fetch_history_v1 VALUES('old','research','root','root','attempt','hash',1,4,'hash')`); err != nil {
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
	var named int
	var fetched sql.NullString
	var reusable sql.NullInt64
	if err = s.db.QueryRow(`SELECT source_named,fetched_at,reusable FROM native_fetch_history_v1 WHERE message_id='old'`).Scan(&named, &fetched, &reusable); err != nil || named != -1 || fetched.Valid || reusable.Valid {
		t.Fatalf("legacy source identity=%d fetched=%v reusable=%v err=%v", named, fetched.Valid, reusable.Valid, err)
	}
	if err = migrateNativeFetchNamed(s.db); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
}

func TestRootNativeFetchReceiptIsAtomicAndAttemptBound(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	args, view := `{"url":"https://example.invalid/?secret=x"}`, "approved source"
	appendNativeFetchIntent(t, s, root, args)
	_, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "karta_fetch_url", ToolCallID: "fetch-call", Content: "raw source"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`CREATE TRIGGER reject_native_fetch BEFORE INSERT ON native_fetch_history_v1 BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	save := func() error {
		return s.SaveRootNativeFetch(t.Context(), "fetch", "research", root, "root", ref.AttemptID, args, view, false, time.Now(), true)
	}
	if err = save(); err == nil {
		t.Fatal("accepted failed receipt")
	}
	var count int
	if err = s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM delegation_result_views WHERE message_id='fetch') + (SELECT COUNT(*) FROM source_reuse_metadata WHERE message_id='fetch')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial commit: %d %v", count, err)
	}
	if _, err = s.db.Exec(`DROP TRIGGER reject_native_fetch`); err != nil {
		t.Fatal(err)
	}
	if err = save(); err != nil {
		t.Fatal(err)
	}
	var argsDigest, viewDigest string
	var size, named int
	if err = s.db.QueryRow(`SELECT args_digest,view_digest,view_bytes,source_named FROM native_fetch_history_v1 WHERE message_id='fetch'`).Scan(&argsDigest, &viewDigest, &size, &named); err != nil {
		t.Fatal(err)
	}
	argsHash, viewHash := sha256.Sum256([]byte(args)), sha256.Sum256([]byte(view))
	if argsDigest != hex.EncodeToString(argsHash[:]) || viewDigest != hex.EncodeToString(viewHash[:]) || size != len(view) || named != 0 {
		t.Fatal("receipt does not bind exact arguments and approved view")
	}
	if err = s.ClearSession("research"); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM native_fetch_history_v1`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("clear retained native source: %d %v", count, err)
	}
}

func TestRootNativeFetchKeepsNamedRootIdentity(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	appendNativeFetchIntent(t, s, root, `{}`)
	if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "karta_fetch_url", ToolCallID: "fetch-call"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRootNativeFetch(t.Context(), "fetch", "research", root, "root", ref.AttemptID, `{}`, "view", true, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	var named int
	if err := s.db.QueryRow(`SELECT source_named FROM native_fetch_history_v1 WHERE message_id='fetch'`).Scan(&named); err != nil || named != 1 {
		t.Fatalf("named root=%d err=%v", named, err)
	}
}

func TestRootNativeFetchRejectsOldAttempt(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	appendNativeFetchIntent(t, s, root, `{}`)
	if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "karta_fetch_url", ToolCallID: "fetch-call"}); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Append(Message{ID: "next", SessionID: "research", ExecutionID: root, Role: "user", Content: "next goal"})
	if err != nil {
		t.Fatal(err)
	}
	newer, err := s.BeginGoalAttempt("research", root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinishGoalAttempt(newer, "completed"); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveRootNativeFetch(t.Context(), "fetch", "research", root, "root", ref.AttemptID, `{}`, "view", false, time.Now(), true); err == nil {
		t.Fatal("older attempt saved after newer attempt")
	}
}

func appendNativeFetchIntent(t *testing.T, s *Store, root, args string) {
	t.Helper()
	raw, err := json.Marshal([]any{map[string]any{"id": "fetch-call", "function": map[string]string{"name": "karta_fetch_url", "arguments": args}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Append(Message{ID: "fetch-intent", SessionID: "research", ExecutionID: root, Role: "assistant", ToolCalls: string(raw)}); err != nil {
		t.Fatal(err)
	}
}

func TestRootNativeFetchRejectsChangedArguments(t *testing.T) {
	t.Parallel()
	s, root, ref := rootMCPFixture(t)
	appendNativeFetchIntent(t, s, root, `{"url":"https://one.invalid"}`)
	if _, err := s.Append(Message{ID: "fetch", SessionID: "research", ExecutionID: root, Role: "tool", Agent: "root", ToolName: "karta_fetch_url", ToolCallID: "fetch-call"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRootNativeFetch(t.Context(), "fetch", "research", root, "root", ref.AttemptID, `{"url":"https://two.invalid"}`, "view", false, time.Now(), true); err == nil {
		t.Fatal("saved source with different arguments from persisted tool call")
	}
}
