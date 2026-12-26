package store

import (
	"database/sql"
	"testing"
)

func TestCompleteChatExchangeRollsBackReplyWhenExecutionCannotClose(t *testing.T) {
	s := openMem(t)
	root, err := s.EnsureSession("chat", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AbandonExecution(root, "already interrupted"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteChatExchange(t.Context(), Message{
		ID: "answer", SessionID: "chat", ExecutionID: root, Role: "assistant", Content: "reply",
	}); err == nil {
		t.Fatal("completion of a closed execution succeeded")
	}
	rows, err := s.Replay("chat", 0, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("failed completion persisted a reply: %v, %v", rows, err)
	}
}

func TestRepairCompletedChatExchanges(t *testing.T) {
	s := openMem(t)
	for _, tc := range []struct {
		name, typ, reason, lastRole, toolCalls, want string
	}{
		{"completed", "chat", RosterGhostReason, "assistant", "", "completed"},
		{"older-answer", "chat", RosterGhostReason, "assistant", "", "interrupted"},
		{"pending", "chat", RosterGhostReason, "user", "", "interrupted"},
		{"tool-intent", "chat", RosterGhostReason, "assistant", `[{"id":"call"}]`, "interrupted"},
		{"genuine", "chat", "interrupted: connection closed", "assistant", "", "interrupted"},
		{"research", "research", RosterGhostReason, "assistant", "", "interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := s.EnsureSession(tc.name, tc.typ)
			if err != nil {
				t.Fatal(err)
			}
			user, err := s.Append(Message{
				ID: tc.name + "-user", SessionID: tc.name, ExecutionID: root, Role: "user", Content: "question",
			})
			if err != nil {
				t.Fatal(err)
			}
			last, err := s.Append(Message{
				ID: tc.name + "-last", SessionID: tc.name, ExecutionID: root, Role: tc.lastRole, ToolCalls: tc.toolCalls,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.AbandonExecution(root, tc.reason); err != nil {
				t.Fatal(err)
			}
			if tc.name != "older-answer" {
				// Pretend the roster interrupted the exchange before its last row landed.
				if _, err := s.db.Exec("UPDATE executions SET finished_at = '2000-01-01T00:00:00Z' WHERE id = ?", root); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.RepairCompletedChatExchanges(); err != nil {
				t.Fatal(err)
			}
			var status, started, finished string
			var reason sql.NullString
			if err := s.db.QueryRow("SELECT status, error, created_at, finished_at FROM executions WHERE id = ?", root).
				Scan(&status, &reason, &started, &finished); err != nil {
				t.Fatal(err)
			}
			if status != tc.want {
				t.Fatalf("status = %q, want %q", status, tc.want)
			}
			if tc.want == "completed" && (reason.Valid || started != fmtTime(user.CreatedAt) || finished != fmtTime(last.CreatedAt)) {
				t.Fatalf("repaired metadata = %v, %q, %q", reason, started, finished)
			}
		})
	}
}
