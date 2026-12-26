package sidecar

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRealProduct is the shell's contract with the REAL product, proven
// without a display: start `agent-jk` (built with its UI) through the sidecar
// in a throwaway home, reach /healthz, fetch / and expect the embedded shell,
// stop it, and see the port closed. Opt-in (`KARTA_DESKTOP_CONFORMANCE=1`,
// inside `task test:desktop`) because it needs the built product binary.
func TestRealProduct(t *testing.T) {
	if os.Getenv("KARTA_DESKTOP_CONFORMANCE") != "1" {
		t.Skip("KARTA_DESKTOP_CONFORMANCE=1 runs it (task test:desktop)")
	}
	bin, err := filepath.Abs(filepath.Join("..", "..", "agent-jk", "bin", "agent-jk"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("the product binary %s is missing — build it with `task build:agent-jk`: %v", bin, err)
	}
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	vault := filepath.Join(t.TempDir(), "wards")
	addr, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	// The product's strict config loader refuses a file without `engine:`;
	// the vault root must be inside the throwaway, never the operator's
	// Documents. Same fixture shape as daemon/apiconformance.
	cfg := fmt.Sprintf("engine: eino\nserver:\n  address: %s\nwards:\n  vault_root: %s\n", addr, vault)
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	sc, err := Start(Spec{
		Bin:     bin,
		Home:    home,
		Address: addr,
		Dir:     repo, // the product finds third_party/ by walking up from its cwd
		Timeout: 180 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sc.Stop() })

	got, err := sc.WaitReady(context.Background())
	if err != nil {
		t.Fatalf("the real product never became ready:\n%s", err)
	}
	if got != addr {
		t.Fatalf("ready on %q, configured %q", got, addr)
	}
	_, port, err := net.SplitHostPort(got)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get("http://127.0.0.1:" + port + "/") // the product this test started, on loopback
	if err != nil {
		t.Fatalf("GET / after readiness: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET / = %d — the product binary was built without its UI? (task build:agent-jk embeds it)", resp.StatusCode)
	}
	if !strings.Contains(string(body), `<div id="app">`) {
		t.Fatalf("GET / served %d bytes without the shell's root element", len(body))
	}
	if err := sc.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err != nil {
			break // refused: the product is gone
		} else {
			c.Close()
		}
		if time.Now().After(deadline) {
			t.Fatalf("the product still listens on %s after Stop", addr)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("desktop conformance: ok — real product ready at %s, / served %d bytes, stopped cleanly", got, len(body))
}
