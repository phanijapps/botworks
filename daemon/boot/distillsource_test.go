package boot

import (
	"strings"
	"testing"

	"zbot/engine/einohand/lib/store"
)

// TestLocalOnlyTranscriptNeverReachesDistillation: the distiller's store
// source drops local-only sessions, so a private transcript is never
// distilled into shared memory. (Split from the local-policy test when
// that policy moved into shards/engine/modelrouting; storeSource stays here.)
func TestLocalOnlyTranscriptNeverReachesDistillation(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.EnsureSession("external-chat", "chat"); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkSessionLocalOnly("external-chat"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Append(store.Message{ID: "private-message", SessionID: "external-chat", ExecutionID: "exec-root-external-chat", Role: "user", Content: "PRIVATE_SENTINEL"}); err != nil {
		t.Fatal(err)
	}
	source := storeSource{db: db}
	sessions, err := source.FinishedSessions(t.Context(), 20, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range sessions {
		for _, message := range session.Messages {
			if strings.Contains(message.Content, "PRIVATE_SENTINEL") {
				t.Fatal("local-only transcript reached distillation source")
			}
		}
	}
}

// A5: the skip is the distiller's terminal-marker rule — a session it
// rules out is never counted toward the limit, so an older unprocessed
// session is reached however many distilled or dead-lettered ones sit
// above it.
func TestFinishedSessionsSkipsTerminalAndLooksPastTheWindow(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	// Three sessions, newest first: done, dead, pending. created_at orders them.
	for _, id := range []string{"pending", "dead", "done"} {
		if _, err := db.EnsureSession(id, "chat"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Append(store.Message{ID: "m-" + id, SessionID: id, ExecutionID: "exec-root-" + id, Role: "user", Content: id}); err != nil {
			t.Fatal(err)
		}
	}
	source := storeSource{db: db}
	var skipped []string
	sessions, err := source.FinishedSessions(t.Context(), 1, func(id string) bool {
		terminal := id == "done" || id == "dead"
		if terminal {
			skipped = append(skipped, id)
		}
		return terminal
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].ID != "pending" {
		t.Fatalf("the pending session is reached through a window of one: %+v", sessions)
	}
	if len(skipped) < 2 {
		t.Fatalf("the terminal sessions were examined and skipped: %v", skipped)
	}
}
