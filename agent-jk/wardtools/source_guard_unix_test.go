//go:build unix

package wardtools

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestWardSourceGuardRejectsNamedPipe(t *testing.T) {
	t.Parallel()
	host, vault := newTestHost(t)
	if _, err := host.Reenter(t.Context(), "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(vault.Root(), "stock-analysis", "AGENTS.md")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := host.SourceIdentity(); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("named pipe accepted as policy")
		}
	case <-time.After(time.Second):
		t.Fatal("named pipe blocked source admission")
	}
	host.Leave()
}
