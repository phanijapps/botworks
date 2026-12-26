package mcp_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"zbot/zh/domain"

	"zbot/shard/tools/mcp"
)

var (
	echoOnce sync.Once
	echoPath string
	echoErr  error
)

// echoBin builds the real stdio MCP test server once for the package.
func echoBin(t *testing.T) string {
	t.Helper()
	echoOnce.Do(func() {
		dir, err := os.MkdirTemp("", "tools-mcp-echo-")
		if err != nil {
			echoErr = err
			return
		}
		bin := filepath.Join(dir, "echo-mcp-server")
		cmd := exec.Command("go", "build", "-o", bin, "./testdata/echoServer")
		if out, err := cmd.CombinedOutput(); err != nil {
			echoErr = fmt.Errorf("build echo server: %w: %s", err, out)
			return
		}
		echoPath = bin
	})
	if echoErr != nil {
		t.Fatal(echoErr)
	}
	return echoPath
}

// procsRunning counts live processes with bin in their cmdline — the
// honest observation that a stdio server's child process exists.
// Linux-only: the test skips elsewhere.
func procsRunning(bin string) int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return -1 // no /proc: the caller skips
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		cl, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err == nil && strings.Contains(string(cl), bin) {
			n++
		}
	}
	return n
}

func requireProc(t *testing.T, bin string) {
	t.Helper()
	if procsRunning(bin) < 0 {
		t.Skip("/proc not available — the child-process observation is Linux-only")
	}
}

// TestExecutorConnectsServersAndCloseKillsThem: the plate's most concrete
// lifecycle proof — a real child process, observed through /proc, gone
// after Close.
func TestExecutorConnectsServersAndCloseKillsThem(t *testing.T) {
	bin := echoBin(t)
	requireProc(t, bin)
	exec := mcp.NewExecutor(context.Background(), map[string]domain.MCPSpec{"echo": {Command: bin, Args: []string{"2"}}}, func(string, ...any) {})
	exec.Refresh(context.Background())
	defer exec.Close()
	if n := len(exec.Tools()); n != 2 {
		t.Fatalf("tools = %d, want 2 (the echo server did not start)", n)
	}
	if procsRunning(bin) == 0 {
		t.Fatal("no echo server process found while the executor runs")
	}
	exec.Close()
	deadline := time.Now().Add(3 * time.Second)
	for procsRunning(bin) > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := procsRunning(bin); n != 0 {
		t.Fatalf("%d echo server process(es) survived Close — the executor leaked its children", n)
	}
}

// TestEmptyManifestsYieldNoTools: no MCP configured contributes nothing.
func TestEmptyManifestsYieldNoTools(t *testing.T) {
	exec := mcp.NewExecutor(context.Background(), map[string]domain.MCPSpec{}, func(string, ...any) {})
	exec.Refresh(context.Background())
	defer exec.Close()
	if n := len(exec.Tools()); n != 0 {
		t.Fatalf("tools = %d, want 0 with no manifests", n)
	}
}

// TestExecutorSatisfiesProvider: the executor IS a domain.Provider, so
// the tools shard composes it without adapting it.
func TestExecutorSatisfiesProvider(t *testing.T) {
	var _ domain.Provider = mcp.NewExecutor(context.Background(), nil, func(string, ...any) {})
}

// TestExecutorFromSourceIsLive (07, reviewer P0): a roster source is read
// on every refresh, so a server changed through Settings is reconciled —
// the map-at-mount form froze the roster (added servers never started,
// removed ones kept running).
func TestExecutorFromSourceIsLive(t *testing.T) {
	t.Parallel()
	bin := echoPath
	roster := map[string]domain.MCPSpec{"echo": {Command: bin, Args: []string{"2"}}}
	exec := mcp.NewExecutorFromSource(context.Background(), func() map[string]domain.MCPSpec { return roster }, func(string, ...any) {})
	defer exec.Close()
	exec.Refresh(context.Background())
	if got := len(exec.Tools()); got != 2 {
		t.Fatalf("initial roster: want 2 tools, got %d", got)
	}
	// Settings changed the server's arguments (here: its tool count).
	roster["echo"] = domain.MCPSpec{Command: bin, Args: []string{"3"}}
	exec.Refresh(context.Background())
	if got := len(exec.Tools()); got != 3 {
		t.Fatalf("after the source changed and Refresh ran: want 3 tools, got %d — the roster is frozen", got)
	}
}
