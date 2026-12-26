package store

import "testing"

func TestSessionDraftRevisionAndDeletion(t *testing.T) {
	s := openMem(t)
	if _, err := s.EnsureSession("draft", "research"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.PutSessionDraft(t.Context(), "draft", "first", 0); err != nil || !ok {
		t.Fatalf("save = %v %v", ok, err)
	}
	if ok, err := s.PutSessionDraft(t.Context(), "draft", "stale", 0); err != nil || ok {
		t.Fatalf("stale save = %v %v", ok, err)
	}
	if text, revision, err := s.SessionDraft(t.Context(), "draft"); err != nil || text != "first" || revision != 1 {
		t.Fatalf("draft = %q %d %v", text, revision, err)
	}
	if ok, err := s.PutSessionDraft(t.Context(), "draft", "", 1); err != nil || !ok {
		t.Fatalf("clear = %v %v", ok, err)
	}
	if text, revision, err := s.SessionDraft(t.Context(), "draft"); err != nil || text != "" || revision != 2 {
		t.Fatalf("draft = %q %d %v", text, revision, err)
	}
	if err := s.DeleteWardSession("draft"); err != nil {
		t.Fatal(err)
	}
	if text, revision, err := s.SessionDraft(t.Context(), "draft"); err != nil || text != "" || revision != 0 {
		t.Fatalf("deleted draft = %q %d %v", text, revision, err)
	}
}
