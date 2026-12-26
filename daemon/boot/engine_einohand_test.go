package boot

import (
	"context"
	"io"
	"log"
	"testing"

	"zbot/engine/einohand"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// TestBootMountsEinohand: the product mounts einohand on the seam (30 —
// the one engine), with the kit the shared recipe needs.
func TestBootMountsEinohand(t *testing.T) {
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
	if err := mounted.mountEngine(ctx, engineMountInputs{reg: registry.New(), provStore: ps, db: db, caps: mounted.caps, paths: paths}, kit); err != nil {
		t.Fatalf("mountEngine: %v", err)
	}
	eng, _, ok := mounted.engine.Get()
	if !ok || eng == nil || eng.Name() != "einohand" {
		t.Fatalf("the seam holds %v, want einohand", eng)
	}
	if kit.catalog == nil || kit.budget == nil || kit.activeWardName == nil {
		t.Fatalf("the kit is incomplete: %+v", kit)
	}
	// 28/30/38b: no pre-run analyst — the budget is the engine's
	// default, told to the model
	if kit.defaultSteps != einohand.DefaultMaxSteps {
		t.Fatalf("kit.defaultSteps = %d, want the engine's default %d", kit.defaultSteps, einohand.DefaultMaxSteps)
	}
	// 20/30: session hosts — ensureWard, runDir, and the two droppers the
	// leave/delete routes need
	if kit.ensureWard == nil || kit.runDir == nil || kit.dropWard == nil || kit.evictWard == nil {
		t.Error("the kit must carry the session hosts")
	}
	// 24: Quick Chat gets the one tool over the chat plane's guarded set
	if kit.chatTools == nil {
		t.Fatal("the engine must replace the chat exchange's typed tools with the command tool")
	}
	chatTools := kit.chatTools([]domain.Tool{&fakeBashProbe{}}, "chat-default", nil)
	if len(chatTools) != 1 || chatTools[0].Def().Name != "bash" {
		t.Fatalf("the chat exchange's tools = %d, want one named bash", len(chatTools))
	}

	if kit.activeWardName("s") != "" {
		t.Error("with no ward provider the engine hosts no wards")
	}
}

// fakeBashProbe stands in for a guarded chat capability.
type fakeBashProbe struct{}

func (fakeBashProbe) Def() domain.Def {
	return domain.Def{Name: "memory_recall", Description: "probe", ParamsJSON: `{"type":"object"}`}
}

func (fakeBashProbe) Exec(context.Context, string) domain.Result { return domain.Result{Output: "ok"} }
