package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"zbot/zh/domain"
)

func TestChatUsageClearRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := t.Context()
	root, err := db.EnsureSession("default", "chat")
	if err != nil {
		t.Fatal(err)
	}
	read := func() *ChatUsage {
		u, err := db.ChatUsage(ctx, "default")
		if err != nil || u == nil {
			t.Fatal(err)
		}
		return u
	}
	if got := read(); got.Last != nil || got.Current != (ChatTotals{}) || got.Historical != (ChatTotals{}) {
		t.Fatal(got)
	}
	prior := ChatResponseUsage{ChatTotals: ChatTotals{Requests: 1, Usage: domain.Usage{Input: domain.Count(1446168, true), Output: domain.Count(63236, true), Cached: domain.Count(0, true)}}}
	if _, err := db.CompleteChatExchange(WithChatUsage(ctx, prior), Message{ID: "prior", SessionID: "default", ExecutionID: root, Role: "assistant", Content: "prior", PromptTokens: sql.NullInt64{Int64: 1446168, Valid: true}, CompletionTokens: sql.NullInt64{Int64: 63236, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	if err = db.ClearSession("default"); err != nil {
		t.Fatal(err)
	}
	cleared := read()
	if cleared.Last != nil || cleared.Current != (ChatTotals{}) || cleared.Historical.Usage.Input.Value != 1446168 || cleared.Historical.Usage.Output.Value != 63236 {
		t.Fatal(cleared)
	}
	if _, err = db.EnsureSession("default", "chat"); err != nil {
		t.Fatal(err)
	}
	usage := domain.Usage{Input: domain.Counter{Value: 83855, Reports: 8}, Output: domain.Counter{Value: 5218, Reports: 8}, Cached: domain.Counter{Value: 51712, Reports: 8}}
	turn := ChatResponseUsage{ChatTotals: ChatTotals{Usage: usage, Requests: 8}, Tools: 9, DurationMS: 66740}
	answer := Message{ID: "reply", SessionID: "default", ExecutionID: root, Role: "assistant", Content: "fictional answer", PromptTokens: sql.NullInt64{Int64: 83855, Valid: true}, CompletionTokens: sql.NullInt64{Int64: 5218, Valid: true}}
	if _, err = db.CompleteChatExchange(WithChatUsage(ctx, turn), answer); err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteChatExchange(WithChatUsage(ctx, turn), answer); err == nil {
		t.Fatal("duplicate completion")
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := read()
	if got.Last == nil || *got.Last != turn || got.Current != turn.ChatTotals || got.Historical.Usage.Input.Value != 1530023 || got.Historical.Usage.Output.Value != 68454 {
		t.Fatal(got)
	}
	if _, err = db.EnsureSession("default", "chat"); err != nil {
		t.Fatal(err)
	}
	failed := ChatResponseUsage{ChatTotals: ChatTotals{Requests: 2, Usage: domain.Usage{Input: domain.Count(50, true), Output: domain.Count(0, true)}}}
	if err = db.FinishChatFailure(ctx, "default", root, "cancelled", "cancelled", failed); err != nil {
		t.Fatal(err)
	}
	if err = db.FinishChatFailure(ctx, "default", root, "cancelled", "cancelled", failed); err == nil {
		t.Fatal("duplicate failure")
	}
	got = read()
	if *got.Last != turn || got.Current.Requests != 10 || got.Current.Usage.Input.Value != 83905 || got.Current.Usage.Input.Reports != 9 || got.Historical.Usage.Input.Value != 1530073 {
		t.Fatal(got)
	}
	if _, err = db.EnsureSession("other", "research"); err != nil {
		t.Fatal(err)
	}
	if u, err := db.ChatUsage(ctx, "other"); err != nil || u != nil {
		t.Fatal(u, err)
	}
}

func TestChatUsageMixedLegacy(t *testing.T) {
	db := openMem(t)
	ctx := t.Context()
	root, err := db.EnsureSession("default", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.DB().Exec("DELETE FROM chat_usage_v1 WHERE session_id='default'"); err != nil {
		t.Fatal(err)
	}
	if err = db.FinishExecution(root, "completed", "", 99999, 1000); err != nil {
		t.Fatal(err)
	}
	before, err := db.ChatUsage(ctx, "default")
	if err != nil || !before.Current.Legacy || !before.Historical.Legacy || before.Historical.Usage.Input.Reports != 0 {
		t.Fatal(before, err)
	}
	if err = db.ClearSession("default"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.EnsureSession("default", "chat"); err != nil {
		t.Fatal(err)
	}
	turn := ChatResponseUsage{ChatTotals: ChatTotals{Requests: 1, Usage: domain.Usage{Input: domain.Count(100, true)}}}
	if _, err = db.CompleteChatExchange(WithChatUsage(ctx, turn), Message{ID: "later", SessionID: "default", ExecutionID: root, Role: "assistant", PromptTokens: sql.NullInt64{Int64: 100, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	got, err := db.ChatUsage(ctx, "default")
	if err != nil || got.Current.Legacy || !got.Historical.Legacy || got.Historical.Usage.Input.Value != 100 {
		t.Fatal(got, err)
	}
	var total int64
	if err := db.DB().QueryRow("SELECT tokens_in FROM executions WHERE id=?", root).Scan(&total); err != nil || total != 100099 {
		t.Fatal(total, err)
	}
}

func TestChatUsageRollback(t *testing.T) {
	db := openMem(t)
	ctx := t.Context()
	root, err := db.EnsureSession("chat", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CompleteChatExchange(WithChatUsage(ctx, ChatResponseUsage{ChatTotals: ChatTotals{Requests: 1}}), Message{ID: "one", SessionID: "chat", ExecutionID: root, Role: "assistant", Content: "answer"}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.DB().Exec(`CREATE TRIGGER fail_clear BEFORE DELETE ON messages BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if err = db.ClearSession("chat"); err == nil {
		t.Fatal("clear unexpectedly succeeded")
	}
	got, err := db.ChatUsage(ctx, "chat")
	if err != nil || got.Last == nil || got.Current.Requests != 1 || got.Historical.Requests != 1 {
		t.Fatal(got, err)
	}
}
