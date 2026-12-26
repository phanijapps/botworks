package boot

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/resourceindex"
	"zbot/shard/memory/alaya"
	"zbot/shard/tools/mcp"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

func resourceRows(ctx context.Context, sys *alaya.System, subject string) int {
	page, err := sys.History(ctx, domain.HistoryRequest{Limit: 200, Scopes: []string{domain.ScopeOperator}})
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range page.Items {
		if r.Subject == subject && r.Status == domain.MemoryStatusActive {
			n++
		}
	}
	return n
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func writeAgent(t *testing.T, dir, name, desc string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte("name: "+name+"\ndescription: "+desc+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The resource index follows the registry (watchRegistry): the first sync
// lands, the worker is STILL RUNNING once watchRegistry returns, a later
// change re-syncs, and the returned stop ends it. The gate refactor left
// the helper's in-body `defer cancel()` in place — the worker was cancelled
// the moment the helper returned, the index never synced at boot and never
// followed a registry change, and nothing tested it (conformance never
// touches the index). The plant that matters is that defer: with it, the
// first waitFor below times out.
func TestWatchRegistryKeepsTheIndexWorkerAlive(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	agents := filepath.Join(t.TempDir(), "agents")
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	writeAgent(t, agents, "scout", "Finds things.")
	skills := filepath.Join(t.TempDir(), "skills")
	shared := filepath.Join(t.TempDir(), "shared")
	reg := registry.New()
	// LoadAll stores a snapshot but never notifies — a change reaches subscribers only
	// through the mutation path (the watcher's), so the change below uses one.
	if _, errs := reg.LoadAll(registry.Dirs{Agents: agents, Skills: skills, SharedSkills: shared, SharedSkillsEnabled: true}); len(errs) != 0 {
		t.Fatalf("loads: %v", errs)
	}
	sys, err := alaya.OpenInMemory(eventbus.New())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sys.Close() }()
	resIndex := &resourceindex.Indexer{Sys: sys, Host: domain.AlayaHostContext{Source: domain.SourceDistiller, AgentID: "resource-index"}}
	mcpExec := mcp.NewExecutor(ctx, nil, func(string, ...any) {})

	stop := watchRegistry(ctx, reg, resIndex, mcpExec, "test")

	// 1. the boot sync: scout is indexed.
	waitFor(t, "the boot sync", func() bool { return resourceRows(ctx, sys, "resource:agent:scout") == 1 })

	// 2. the worker OUTLIVES the call: a skill published after watchRegistry
	//    returned, through the registry's own mutation path, is indexed too.
	writeSkillMD(t, filepath.Join(skills, "mapper", "SKILL.md"), "mapper", "Maps things.")
	reg.RefreshSharedSkills() // reloads the skill kinds and notifies the diff
	waitFor(t, "a registry change after the helper returned", func() bool { return resourceRows(ctx, sys, "resource:skill:mapper") == 1 })

	// 3. the stop ends it: the same kind of change after stop is not indexed.
	stop()
	writeSkillMD(t, filepath.Join(skills, "late", "SKILL.md"), "late", "Arrives after the stop.")
	reg.RefreshSharedSkills()
	time.Sleep(300 * time.Millisecond)
	if n := resourceRows(ctx, sys, "resource:skill:late"); n != 0 {
		t.Fatalf("the stop did not end the worker: %d row(s) indexed after it", n)
	}
}
