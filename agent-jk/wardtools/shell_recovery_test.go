package wardtools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/zh/domain"
)

func TestEvidenceShellRecovery(t *testing.T) {
	host, vault := newTestHost(t)
	use := UseTool{Host: host, Vault: vault}
	if err := use.Exec(t.Context(), `{"name":"stock-analysis"}`).Err; err != nil {
		t.Fatal(err)
	}
	ctx := domain.WithRunScope(t.Context(), domain.RunScope{SessionID: "fixture"})
	shell := ShellTool{Host: host}
	capture := func() Result {
		result := shell.Exec(ctx, `{"command":"python3 -c 'print(\"A\" * 70000)'"}`)
		if result.Err != nil || result.Recovery == nil {
			t.Fatal("no recovery handle", result.Err)
		}
		return result
	}
	first := capture()
	rel := first.Recovery()
	if !strings.HasPrefix(rel, "data/shell/") {
		t.Fatal(rel)
	}
	file := filepath.Join(host.Active().Dir, rel)
	raw, err := os.ReadFile(file)
	if err != nil || len(raw) != 70001 {
		t.Fatal(err, len(raw))
	}
	if err := os.WriteFile(file, []byte(strings.Repeat("B", len(raw))), 0644); err != nil {
		t.Fatal(err)
	}
	if first.Recovery() != "" {
		t.Fatal("same-size rewrite accepted")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if first.Recovery() != "" {
		t.Fatal("removed location disclosed")
	}
	second := capture()
	if second.Recovery() == "" {
		t.Fatal("missing authorized reference")
	}
	host.Leave()
	if second.Recovery() != "" {
		t.Fatal("cross-ward location disclosed")
	}
}
