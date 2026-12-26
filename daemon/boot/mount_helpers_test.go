package boot

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"

	"zbot/shard/engine/config"
	"zbot/shard/engine/registry"
	alaya "zbot/shard/memory/alaya"
	"zbot/zh/eventbus"
)

// mountForTest mounts the plate and the memory piece for either build; the
// engine's adoption of the tool plane is the caller's (the eino tests hand
// in adoptMCPTools; an engine-less test hands in nil).
func mountForTest(t *testing.T, ctx context.Context, home, mcps string, adopt func(*engineKit)) (*mounts, *alaya.System) {
	t.Helper()
	mounted, err := mountAll(ctx, registry.Dirs{MCPs: mcps}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("mountAll: %v", err)
	}
	kit := &engineKit{}
	if adopt != nil {
		adopt(kit)
	}
	mounted.mountTools(ctx, kit, func(string, ...any) {})
	bus := eventbus.New()
	memReq, _, err := resolveMemoryRequest(config.Config{}, filepath.Join(home, "data"), bus, false)
	if err != nil {
		t.Fatalf("memory request: %v", err)
	}
	mounted.memoryOpen = func(string, alaya.Options) (*alaya.System, error) { return alaya.OpenInMemory(bus) } // the wiring is the subject, not the real
	if err := mounted.mountMemory(ctx, memReq); err != nil {
		t.Fatalf("mount memory: %v", err)
	}
	sys := mounted.getMemory()
	t.Cleanup(func() { _ = mounted.Shutdown(ctx) })
	return mounted, sys
}

// mkdirAll creates a directory tree for a test home.
func mkdirAll(p string) error { return os.MkdirAll(p, 0o755) }
