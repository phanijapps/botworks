package store

import "testing"

// The mint's exact inverse, by prefix (contract-parity D-G4) — not by the
// row, which LeaveWard can clear.
func TestIsWardenID(t *testing.T) {
	for id, want := range map[string]bool{
		"ward-stock-analysis": true,
		"ward-":               true,
		"research-123-1":      false,
		"default":             false,
		"":                    false,
		"eward-x":             false,
	} {
		if got := IsWardenID(id); got != want {
			t.Errorf("IsWardenID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestEnsureWardenSessionMintsWardenIDs(t *testing.T) {
	s := openMem(t)
	id, created, err := s.EnsureWardenSession("briefs")
	if err != nil || !created || !IsWardenID(id) {
		t.Fatalf("first ensure: id=%q created=%v err=%v", id, created, err)
	}
	if id2, created2, _ := s.EnsureWardenSession("briefs"); id2 != id || created2 {
		t.Fatalf("second ensure: id=%q created=%v (want %q, false)", id2, created2, id)
	}
}
