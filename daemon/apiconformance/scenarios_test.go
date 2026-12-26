package apiconformance

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The suite is opt-in (ZBOT_CONFORMANCE=1, task test:conformance): it
// builds and starts the real daemon. Decided BEFORE any build, so the
// budget gate's `go test ./...` never pays for it.
func TestMain(m *testing.M) {
	if !optIn() {
		println("apiconformance: set ZBOT_CONFORMANCE=1 to run the client conformance suite (task test:conformance); its two suite tests skip, the plain unit tests run")
	}
	code := m.Run()
	Cleanup() // the built daemon binary's temp dir
	os.Exit(code)
}

type snapshot struct {
	exists bool
	names  map[string]int64
}

func snapDir(path string) snapshot {
	s := snapshot{names: map[string]int64{}}
	entries, err := os.ReadDir(path)
	if err != nil {
		return s
	}
	s.exists = true
	for _, e := range entries {
		info, err := e.Info()
		if err == nil {
			s.names[e.Name()] = info.ModTime().UnixNano()
		}
	}
	return s
}

// TestFixture starts and stops the daemon the way every scenario needs
// it, and proves the "never touches the operator's home" scenario: the
// temp vault and cache exist, the operator's default vault root is not
// created (or is unchanged), and nothing was written under ~/.zbot.
func TestFixture(t *testing.T) {
	if !optIn() {
		t.Skip("the client conformance suite is opt-in (ZBOT_CONFORMANCE=1)")
	}
	realHome, _ := os.UserHomeDir()
	defaultVault := filepath.Join(realHome, "Documents", "wards")
	before := snapDir(defaultVault)
	realZbot := snapDir(filepath.Join(realHome, ".zbot", "config"))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.Background()) })

	if _, err := os.Stat(filepath.Join(d.root, "vault")); err != nil {
		t.Fatalf("the temp vault does not exist: %v", err)
	}
	// The derived caches live UNDER THE HOME (daemon-parity-2 D-N4): the
	// tokenizer cache under the throwaway home, nothing under the fake HOME's
	// ~/.cache and nothing under the operator's.
	if _, err := os.Stat(filepath.Join(d.home, "data", "cache", "tokenizer")); err != nil {
		t.Errorf("the tokenizer cache is not under the home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(d.fakeHome, ".cache")); !os.IsNotExist(err) {
		t.Errorf("something was created under the fake HOME's ~/.cache (stat err = %v)", err)
	}
	after := snapDir(defaultVault)
	if !before.exists && after.exists {
		t.Errorf("the operator's default vault root %s was created by the suite", defaultVault)
	}
	if before.exists && len(after.names) != len(before.names) {
		t.Errorf("the operator's default vault root changed: %d → %d entries", len(before.names), len(after.names))
	}
	if got := snapDir(filepath.Join(realHome, ".zbot", "config")); len(got.names) != len(realZbot.names) {
		t.Errorf("the operator's ~/.zbot/config changed: %d → %d entries", len(realZbot.names), len(got.names))
	}
}

func TestScenarios(t *testing.T) {
	if !optIn() {
		t.Skip("the client conformance suite is opt-in (ZBOT_CONFORMANCE=1)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(ctx) })
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	RunAll(ctx, t, driver)
}

type manifest struct {
	Scenarios []struct {
		ID      string   `json:"id"`
		Clients []string `json:"clients"`
	} `json:"scenarios"`
}

// TestManifestCoverage: every manifest id has a scenario, every scenario
// has an id, ids are unique — the Go half of two-sided coverage.
func TestManifestCoverage(t *testing.T) {
	path := filepath.Join(mustBackend(t), "..", "contracts", "conformance-scenarios.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("the manifest does not parse: %v", err)
	}
	have := map[string]bool{}
	for _, s := range Scenarios {
		if s.DaemonOnly {
			continue // a daemon-configuration scenario has no client half in the manifest
		}
		if s.ID == "" {
			t.Fatalf("a scenario has no id")
		}
		if have[s.ID] {
			t.Fatalf("scenario %q is registered twice", s.ID)
		}
		have[s.ID] = true
	}
	for _, s := range m.Scenarios {
		if !have[s.ID] {
			t.Errorf("manifest id %q has no Go scenario (add one to Scenarios in scenarios.go)", s.ID)
		}
		delete(have, s.ID)
	}
	for id := range have {
		t.Errorf("Go scenario %q is not in the manifest (add it to contracts/conformance-scenarios.json)", id)
	}
}

func mustBackend(t *testing.T) string {
	t.Helper()
	dir, err := DaemonDir()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
