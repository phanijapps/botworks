package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// daemon-parity-2 D-N1: with ZBOT_HOME unset, the server's resolved home
// (SetHome) is where the preferences document and the distillation
// settings land — the daemon's --home flag reaches every file.
func TestHomeReachesEveryFile(t *testing.T) {
	t.Setenv("ZBOT_HOME", "")
	home := t.TempDir()
	s := &Server{}
	s.SetHome(home)
	if got := s.homeDir(); got != home {
		t.Fatalf("homeDir = %q, want %q", got, home)
	}
	if got := s.distillationPath(); got != filepath.Join(home, "config", "distillation.json") {
		t.Fatalf("distillationPath = %q", got)
	}
	if got := s.uiPrefsHome(); got != home {
		t.Fatalf("uiPrefsHome = %q", got)
	}
	if got := s.intentSettingsPath(); got != filepath.Join(home, "config", "intent-analysis.json") {
		t.Fatalf("intentSettingsPath = %q", got)
	}
	// the fallback chain still holds without SetHome
	t.Setenv("ZBOT_HOME", "/elsewhere")
	if got := (&Server{}).homeDir(); got != "/elsewhere" {
		t.Fatalf("fallback homeDir = %q", got)
	}
	_ = context.Background
	_ = os.Getenv
}
