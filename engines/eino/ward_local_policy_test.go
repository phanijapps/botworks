package eino

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/shard/engine/compaction"
	"zbot/zh/domain"
)

func TestLocalOnlyWardCannotBeEnteredMidRun(t *testing.T) {
	vault := newWardVault(t)
	path := filepath.Join(vault.Root(), "stock-analysis", ".zbot", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("local_only: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	host := vault.NewHost()
	for _, tool := range wardToolSet(runInput{wardHost: host}) {
		if tool.Def().Name != "ward_use" {
			continue
		}
		result := tool.Exec(t.Context(), `{"name":"stock-analysis"}`)
		if result.Err == nil || !strings.Contains(result.Err.Error(), "selected before") || host.Active() != nil {
			t.Fatalf("unsafe ward entry: %+v", result)
		}
		return
	}
	t.Fatal("ward tool missing")
}

func TestLocalOnlyUsesLocalCompactor(t *testing.T) {
	remote := &compaction.Service{}
	a := &Adapter{compactorFor: func(string, string) domain.Compactor { return remote }}
	if got := a.compactorForRun(runInput{localOnly: true}); got != nil {
		t.Fatal("missing local compactor fell back to ordinary compactor")
	}
}
