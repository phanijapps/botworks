//go:build !einohand

package boot

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	einoengine "zbot/engine/eino"
	"zbot/shard/engine/registry"
	"zbot/shard/tools/core"
)

// The two MCP wiring facts 07's review found the oracle could not see
// (the conformance manifest has no MCP scenario): the root wires the
// executor's live tool set into the engine, and Shutdown offs the tools
// piece — which is what kills the MCP server children (constitution:
// "killed at Off"). Both regressed silently once; both are pinned here
// against a real stdio MCP server (the tools shard's echo fixture).
func TestMountToolsWiresTheEngineAndShutdownKillsTheChildren(t *testing.T) {
	if _, err := os.Stat("/proc"); err != nil {
		t.Skip("/proc not available — the child-process observation is Linux-only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// The echo server binary (a real MCP stdio server; argv[1] = tool count).
	bin := filepath.Join(t.TempDir(), "echo-server")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./testdata/echoServer")
	build.Dir = filepath.Join("..", "..", "shards", "tools", "mcp")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build echo server: %v\n%s", err, out)
	}
	// A registry whose only MCP manifest points at it.
	home := t.TempDir()
	mcps := filepath.Join(home, "config", "mcps")
	if err := os.MkdirAll(mcps, 0o755); err != nil {
		t.Fatal(err)
	}
	spec := "command: " + bin + "\nargs: [\"2\"]\n"
	if err := os.WriteFile(filepath.Join(mcps, "echo.yaml"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	dirs := registry.Dirs{MCPs: mcps}
	mounted, err := mountAll(ctx, dirs, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("mountAll: %v", err)
	}
	eng := einoengine.New(nil, nil, nil, core.BuiltinProvider{}, nil)
	mounted.mountTools(ctx, &engineKit{afterToolsMounted: adoptMCPTools(eng)}, func(string, ...any) {})

	// (1) The engine offers the executor's tools.
	names := eng.MCPToolNames()
	if len(names) != 2 {
		t.Fatalf("the engine must offer the MCP executor's tools (SetMCPTools wired with the live set); got %v", names)
	}
	// (2) The server is a live child the executor owns.
	pid := childPid(t, bin)
	if pid <= 0 {
		t.Fatal("the echo server child was not found under /proc")
	}
	// (3) Shutdown offs the tools piece BY NAME — its binding is withdrawn
	// (the piece's scope ended, so its undo ran) and the child dies with
	// it. Naming a piece that does not exist is a silent no-op in the
	// plate, which is exactly how this once regressed.
	if err := mounted.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if _, _, bound := mounted.tools.Get(); bound {
		t.Fatal("the tools piece is still mounted after Shutdown — its Off (the children's kill) never ran; unmount it by its NAME")
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the MCP server child (pid %d) survived Shutdown — the tools piece was not turned off", pid)
}

// childPid finds the echo server's process by its cmdline under /proc.
func childPid(t *testing.T, bin string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		ents, _ := os.ReadDir("/proc")
		for _, e := range ents {
			raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
			if err != nil || !strings.Contains(string(raw), bin) {
				continue
			}
			var pid int
			if _, err := fmt.Sscanf(e.Name(), "%d", &pid); err == nil {
				return pid
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return -1
}

func alive(pid int) bool {
	_, err := os.Stat(filepath.Join("/proc", strconv.Itoa(pid)))
	return err == nil
}
