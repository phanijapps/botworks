package providers

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestModelAccountKeyringNamespace(t *testing.T) {
	home := t.TempDir()
	a, err := NewModelAccountKeyringStore(home)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewModelAccountKeyringStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if a.user("x") == b.user("x") || a.user("x") == NewKeyringStore(home).user("x") || a.user("x") == NewConnectorKeyringStore(home).user("x") {
		t.Fatal("namespace collision")
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(home, alias); err != nil {
		t.Fatal(err)
	}
	c, err := NewModelAccountKeyringStore(alias)
	if err != nil || a.user("x") != c.user("x") {
		t.Fatal("home alias changed credential namespace", err)
	}
}
func TestModelAccountKeyringAdmission(t *testing.T) {
	k, err := NewModelAccountKeyringStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	k.ops.set = func(_, _, value string) error {
		if value != "first" {
			t.Error("expired waiter ran")
			return nil
		}
		close(started)
		<-release
		return nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- k.Set(ctx, "key", "first") }()
	<-started
	cancel()
	if err := <-done; err == nil {
		t.Fatal("expected timeout")
	}
	waiter, stop := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer stop()
	if err := k.Set(waiter, "key", "second"); err == nil {
		t.Fatal("waiter admitted")
	}
	close(release)
	k.ops.delete = func(_, _ string) error { return nil }
	if err := k.Delete(t.Context(), "key"); err != nil {
		t.Fatal(err)
	}
}
