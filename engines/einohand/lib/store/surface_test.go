package store

import (
	"database/sql"
	"errors"
	"testing"
)

func TestSurfacePublicationAtomicAndRetained(t *testing.T) {
	s := openMem(t)
	exec, err := s.EnsureSession("surface", "research")
	if err != nil {
		t.Fatal(err)
	}
	m := Message{ID: "msg-failed", SessionID: "surface", ExecutionID: exec, Role: "assistant", Content: "answer", Surface: `{"version":"v1.0"}`}
	event := Event{ID: "evt-duplicate", SessionID: "surface", ExecutionID: exec, Kind: "surface_published", Payload: "{}"}
	if err = s.AppendEvent(event); err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteSurface(m, event, 10, 2); err == nil {
		t.Fatal("expected publication event write to fail")
	}
	if rows, err := s.Replay("surface", 0, 10); err != nil || len(rows) != 0 {
		t.Fatalf("failed card leaked: %+v %v", rows, err)
	}
	event.ID = "evt-published"
	m.ID = "msg-complete"
	if err = s.CompleteSurface(m, event, 10, 2); err != nil {
		t.Fatal(err)
	}
	if err = s.SetSessionWard("surface", "notes"); err != nil {
		t.Fatal(err)
	}
	if data, ward, err := s.SavedSurface(t.Context(), "surface", m.ID); err != nil || ward != "notes" || data != m.Surface {
		t.Fatalf("saved surface = %s %s %v", data, ward, err)
	}
	if _, _, err := s.SavedSurface(t.Context(), "different-session", m.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign session access = %v", err)
	}
	if _, err = s.EnsureSession("surface", "research"); err != nil {
		t.Fatal(err)
	}
	if err = s.FinishExecution(exec, "failed", "later attempt failed", 1, 0); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.Replay("surface", 0, 10); err != nil || len(rows) != 1 || rows[0].ID != m.ID || rows[0].Surface != m.Surface {
		t.Fatalf("later failure hid the first card: %+v %v", rows, err)
	}
}
