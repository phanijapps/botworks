package chat

import (
	"errors"
	"testing"

	"zbot/engine/einohand/lib/providers"
)

func TestVaultDeletionAdmission(t *testing.T) {
	s := &Service{}
	run, ok := s.TrySessionLease("research")
	if !ok {
		t.Fatal("research admission failed")
	}
	if _, ok := s.TryVaultDeletion(); ok {
		t.Fatal("deletion admitted during research")
	}
	run()
	s.sendMu.Lock()
	if _, ok := s.TryVaultDeletion(); ok {
		t.Fatal("deletion admitted during quick chat")
	}
	s.sendMu.Unlock()
	release, ok := s.TryVaultDeletion()
	if !ok {
		t.Fatal("idle deletion refused")
	}
	if _, ok := s.TrySessionLease("scheduled"); ok {
		t.Fatal("run admitted during deletion")
	}
	if _, ok := s.TryVaultDeletion(); ok {
		t.Fatal("overlapping deletion admitted")
	}
	release()
	run, ok = s.TrySessionLease("scheduled")
	if !ok {
		t.Fatal("admission not restored")
	}
	run()
}

func TestLeanClearExcludesExchangeAndInvalidatesQueuedSend(t *testing.T) {
	s := &Service{}
	s.sendMu.Lock()
	if _, ok := s.TryLeanClear(); ok {
		t.Fatal("clear admitted while exchange held lock")
	}
	s.sendMu.Unlock()
	epoch := s.clearEpoch.Load()
	release, ok := s.TryLeanClear()
	if !ok {
		t.Fatal("idle clear refused")
	}
	release(true)
	if outcome := s.runExchange(t.Context(), nil, "queued", "p", "m", epoch, nil, nil, nil); outcome.Err == nil {
		t.Fatal("queued send survived clear")
	}
}

func TestQuickChatSharesSessionLeaseWithGoalRuns(t *testing.T) {
	s, st := newService(t, &fakeCompleter{responses: []providers.ChatResponse{plainResp("reply")}})
	ctx := t.Context()
	release, ok := s.TrySessionLease(DefaultSessionID)
	if !ok {
		t.Fatal("could not reserve goal session")
	}
	out := s.SendIn(ctx, DefaultSessionID, "hello", "test", "model")
	if !errors.Is(out.Err, ErrSessionBusy) {
		t.Fatalf("quick chat overlapped with a goal: %v", out.Err)
	}
	if rows, err := st.Replay(DefaultSessionID, 0, 10); err != nil || len(rows) != 0 {
		t.Fatalf("rejected chat wrote transcript rows: %v, %v", rows, err)
	}
	release()

	streamCtx, endStream, err := s.AdmitStream(ctx, DefaultSessionID)
	if err != nil {
		t.Fatal(err)
	}
	defer endStream()
	out = s.SendStreamIn(streamCtx, DefaultSessionID, "hello", "test", "model", nil)
	if out.Err != nil || len(out.Rows) != 2 {
		t.Fatalf("admitted quick chat stream failed: %+v", out)
	}
}
