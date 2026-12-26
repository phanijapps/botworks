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
	sessions, err := source.FinishedSessions(t.Context(), 20)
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
