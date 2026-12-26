package chat

import (
	"context"
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/store"
)

func TestDollarAgentCommandRoutesThroughEngineAndStreamsAnswer(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	svc := New(st, nil, nil, nil, nil, nil, nil)
	var routedText string
	svc.SetResearchPath(func(_ context.Context, sessionID, text, _, _ string) SendOutcome {
		routedText = text
		return SendOutcome{
			Rows:      []store.Message{{SessionID: sessionID, Role: "assistant", Content: "coded it cleanly"}},
			EndCursor: 2,
		}
	})

	var streamed string
	out := svc.SendStreamIn(t.Context(), DefaultSessionID, "$coder refactor foo", "p", "m", func(d Delta) {
		streamed += d.Text
	})
	if out.Err != nil {
		t.Fatalf("SendStreamIn($coder): %v", out.Err)
	}
	if routedText != "$coder refactor foo" {
		t.Fatalf("expected routed text '$coder refactor foo', got %q", routedText)
	}
	if streamed != "coded it cleanly" {
		t.Fatalf("expected streamed final answer, got %q", streamed)
	}

	// Overlapping streams on DefaultSessionID must fail admission with ErrSessionBusy.
	_, release, err := svc.AdmitStream(t.Context(), DefaultSessionID)
	if err != nil {
		t.Fatalf("first AdmitStream(default): %v", err)
	}
	if _, _, err := svc.AdmitStream(t.Context(), DefaultSessionID); err == nil {
		t.Fatal("overlapping AdmitStream(default) must fail with ErrSessionBusy")
	}
	release()
}
