package boot

import (
	"path/filepath"
	"testing"
)

func TestDaemonHomeExclusiveOwnership(t *testing.T) {
	home := t.TempDir()
	owner, err := lockDaemonHome(home)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := lockDaemonHome(filepath.Join(home, ".")); err == nil {
		_ = second.Close()
		t.Fatal("second daemon acquired same home")
	}
	other, err := lockDaemonHome(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = other.Close()
	_ = owner.Close()
	next, err := lockDaemonHome(home)
	if err != nil {
		t.Fatal(err)
	}
	_ = next.Close()
}
