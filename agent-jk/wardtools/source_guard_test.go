package wardtools

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWardSourceGuardTracksPolicyAndTransitions(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	first, err := host.SourceIdentity()
	if err != nil || first.Ward != "stock-analysis" || len(first.Token) != 64 || len(first.Policy) != 64 {
		t.Fatalf("source identity: %+v %v", first, err)
	}
	if _, err = host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	again, err := host.SourceIdentity()
	if err != nil || again.Token != first.Token || again.Policy != first.Policy || again.Epoch == first.Epoch {
		t.Fatalf("reentry changed durable identity: %+v %v", again, err)
	}
	if err = host.WithSourceIdentity(first, true, func() error { t.Fatal("changed epoch bound"); return nil }); err == nil {
		t.Fatal("in-flight reentry accepted")
	}
	if err = host.WithSourceIdentity(first, false, func() error { return nil }); err != nil {
		t.Fatalf("same ward incarnation rejected: %v", err)
	}
	config := filepath.Join(vault.Root(), "stock-analysis", ".zbot", "config.yaml")
	if err = os.WriteFile(config, []byte("local_only: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = host.WithSourceIdentity(again, false, func() error { t.Fatal("changed policy bound"); return nil }); err == nil {
		t.Fatal("changed policy accepted")
	}
}

func TestWardSourceGuardDoesNotWriteVault(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	defer host.Leave()
	for _, relative := range []string{"AGENTS.md", "ward-conf.yaml", filepath.Join(".zbot", "config.yaml")} {
		path := filepath.Join(vault.Root(), "stock-analysis", relative)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		identity, err := host.SourceIdentity()
		if err != nil {
			t.Fatal(err)
		}
		if err = host.WithSourceIdentity(identity, false, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("source guard changed %s: %v", relative, err)
		}
	}
}

func TestWardSourceGuardRedactsInvalidPolicy(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(vault.Root(), "stock-analysis", ".zbot", "config.yaml")
	if err := os.WriteFile(config, []byte("local_only: secret-sentinel\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := host.SourceIdentity(); err == nil || strings.Contains(err.Error(), "secret-sentinel") || strings.Contains(err.Error(), vault.Root()) {
		t.Fatalf("invalid ward policy exposed details: %v", err)
	}
	host.Leave()
}

func TestWardSourceGuardDetectsReplacementAndEditDuringBind(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	first, err := host.SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(vault.Root(), "stock-analysis", "AGENTS.md")
	if err = host.WithSourceIdentity(first, false, func() error { return os.WriteFile(path, []byte("changed"), 0o644) }); err == nil {
		t.Fatal("edit during binding was not detected")
	}
	changed, err := host.SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(vault.Root(), "stock-analysis")
	if err = os.Rename(dir, dir+"-old"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err = host.WithSourceIdentity(changed, false, func() error { t.Fatal("replaced ward bound"); return nil }); err == nil {
		t.Fatal("replaced directory accepted")
	}
	host.Leave()
	if host.sourceGuard != nil {
		t.Fatal("leave retained directory handle")
	}
}

func TestWardSourceCommitRejectsPolicyChangeBeforeCommit(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	defer host.Leave()
	identity, err := host.SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	committed := false
	err = host.WithSourceCommit(identity, func() error {
		return os.WriteFile(filepath.Join(vault.Root(), "stock-analysis", "AGENTS.md"), []byte("changed"), 0o644)
	}, func() error { committed = true; return nil })
	if err == nil || committed {
		t.Fatalf("changed policy committed: %v", err)
	}
}

func TestWardSourceCommitSameEpochRejectsReentry(t *testing.T) {
	t.Parallel()
	host, _ := newTestHost(t)
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	defer host.Leave()
	identity, err := host.SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	prepared, committed := false, false
	err = host.WithSourceCommitSameEpoch(identity, func() error { prepared = true; return nil }, func() error { committed = true; return nil })
	if err == nil || prepared || committed {
		t.Fatalf("re-entered ward accepted stale read: prepared=%v committed=%v err=%v", prepared, committed, err)
	}
}

// History admission binds to the same ward by name and applies the current
// policy through the admission itself. The token is process-local and Karta
// touches last_used in the hashed ward config on every entry, so neither the
// recorded token nor the recorded policy digest can be required to hold still
// across a continuation; a different ward still is.
func TestWardIdentityBindsAcrossPolicyTouchButNotAcrossWards(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	recorded, err := host.SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(vault.Root(), "stock-analysis", ".zbot", "config.yaml")
	if err = os.WriteFile(config, []byte("last_used: 2026-12-04T16:44:14Z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = host.WithSourceIdentity(recorded, false, func() error { return nil }); err == nil {
		t.Fatal("a policy change must still stop an in-flight source commit")
	}
	bound := false
	if err = host.WithWardIdentity(recorded, func() error { bound = true; return nil }); err != nil || !bound {
		t.Fatalf("history admission refused a policy-only change in the same ward: %v", err)
	}
	// The token is process-local and discarded on Leave: a restarted daemon
	// (or the next run) must still be able to reauthorize the same ward.
	restarted := recorded
	restarted.Token = strings.Repeat("0", 64)
	restarted.Policy = strings.Repeat("1", 64)
	bound = false
	if err = host.WithWardIdentity(restarted, func() error { bound = true; return nil }); err != nil || !bound {
		t.Fatalf("history admission refused the same ward after a token change: %v", err)
	}
	other := recorded
	other.Ward = "another-ward"
	if err = host.WithWardIdentity(other, func() error { t.Fatal("another ward bound"); return nil }); err == nil {
		t.Fatal("history admission accepted a different ward")
	}
}
