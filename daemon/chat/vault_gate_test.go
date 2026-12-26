package chat

import "testing"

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
	if outcome := s.runExchange(t.Context(), nil, "queued", "p", "m", epoch, nil, nil); outcome.Err == nil {
		t.Fatal("queued send survived clear")
	}
}
