//go:build einohand

package boot

import (
	"io"
	"log"
	"testing"

	"zbot/shard/engine/config"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
)

// TestHandBuildMountsEinohand: this build mounts einohand on the seam —
// the engine the tag selected, and no eino machinery in the kit.
func TestHandBuildMountsEinohand(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	if err := mkdirAll(home); err != nil {
		t.Fatal(err)
	}
	mounted, err := mountAll(ctx, registry.Dirs{}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("mountAll: %v", err)
	}
	t.Cleanup(func() { _ = mounted.Shutdown(ctx) })
	db, err := store.Open(home + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	paths := config.NewPaths(home)
	if err := mkdirAll(paths.ProvidersDir); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ps.Close)
	kit := &engineKit{}
	if err := mounted.mountEngine(ctx, engineMountInputs{cfg: config.Config{}, reg: registry.New(), provStore: ps, db: db, caps: mounted.caps, paths: paths}, kit); err != nil {
		t.Fatalf("mountEngine: %v", err)
	}
	eng, _, ok := mounted.engine.Get()
	if !ok || eng == nil || eng.Name() != "einohand" {
		t.Fatalf("the seam holds %v, want einohand", eng)
	}
	if kit.catalog == nil || kit.budget == nil || kit.activeWardName == nil {
		t.Fatalf("the kit is incomplete: %+v", kit)
	}
	for name, fn := range map[string]bool{"recovery": kit.recovery != nil, "ensureWard": kit.ensureWard != nil, "bindWards": kit.bindWards != nil,
		"setModelValidator": kit.setModelValidator != nil, "afterToolsMounted": kit.afterToolsMounted != nil, "dropWard": kit.dropWard != nil,
		"evictWard": kit.evictWard != nil, "dropSourceIndex": kit.dropSourceIndex != nil} {
		if fn {
			t.Errorf("the hand build must not carry eino machinery: %s is set", name)
		}
	}
	if kit.progressiveSkills {
		t.Error("the hand build has no skill tool until change 20")
	}
	if kit.rendersRoster {
		t.Error("einohand does not fill the roster marker: the persona must be composed without it")
	}
	if kit.activeWardName("s") != "" {
		t.Error("the hand build hosts no wards until change 20")
	}
}
