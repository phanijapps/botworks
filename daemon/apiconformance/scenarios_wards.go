package apiconformance

// The ward-route capability probe and the wards-less scenario (07). A
// daemon binds a WardVault or not — both are conforming configurations
// (06 Decision 3); the probe tells them apart and treats anything else
// as a broken gate.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	c "zbot/daemon/apiclient"
)

// wardsState is what GET /api/wards says about the daemon: a wards-less
// daemon does not mount the route (404 — 06's gate); a daemon with a vault
// lists it (200). Anything else is a BROKEN gate — routes mounted without a
// vault — and is itself a conformance failure, never a skip.
type wardsState int

const (
	wardsLess wardsState = iota
	wardsVaulted
)

func probeWards(tb testing.TB, d *Driver) wardsState {
	tb.Helper()
	res, err := http.Get(d.Addr + "/api/wards")
	if err != nil {
		tb.Fatalf("probe GET /api/wards: %v", err)
	}
	res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotFound:
		return wardsLess
	case http.StatusOK:
		return wardsVaulted
	default:
		tb.Fatalf("GET /api/wards answered %s: neither 404 (no vault, routes not mounted) nor 200 (vault) — the ward gate is broken", res.Status)
		return wardsLess
	}
}

// scenarioWardsUnwired (07): the daemon without a vault — healthz serves,
// the ward routes are absent (404, not a stub), the session routes serve,
// the throwaway home holds the storage rule's layout and NO plaintext
// credential material, no vault directory was created, and a plain
// session carries is_warden=false everywhere the marker surfaces (the
// wards-less half of the session.warden-marker contract).
func scenarioWardsUnwired(ctx context.Context, d *Driver) error {
	if res, err := http.Get(d.Addr + "/healthz"); err != nil || res.StatusCode != 200 {
		return fmt.Errorf("healthz: %w (%s)", err, status(res))
	} else {
		res.Body.Close()
	}
	if res, err := http.Get(d.Addr + "/api/wards"); err != nil || res.StatusCode != 404 {
		return fmt.Errorf("GET /api/wards on a daemon without a vault: want 404, got %s: %w", status(res), err)
	} else {
		res.Body.Close()
	}
	home := d.daemon.Home()
	for _, dir := range []string{"data", "config"} {
		if _, err := os.Stat(filepath.Join(home, dir)); err != nil {
			return fmt.Errorf("storage rule layout: ~/%s missing from the throwaway home: %w", dir, err)
		}
	}
	// No vault: the daemon never bootstrapped one (the default root is
	// $HOME/Documents/wards — "no vault bound" evidenced by the filesystem,
	// not only by a missing route).
	fakeHome := filepath.Dir(home)
	if _, err := os.Stat(filepath.Join(fakeHome, "Documents", "wards")); !os.IsNotExist(err) {
		return fmt.Errorf("a wards-less daemon must not create a vault directory (Documents/wards exists or is unreadable: %w)", err)
	}
	// Storage rule 1: credential VALUES never in files. Scan the home.
	if leak := firstCredentialLikeLine(home); leak != "" {
		return fmt.Errorf("plaintext credential material under the home: %s", leak)
	}
	// The marker contract's wards-less half: a plain shell is never a warden.
	title := "a plain shell"
	shell, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil || shell.JSON201 == nil {
		return fmt.Errorf("create shell: %w (status %s)", err, status(shell.HTTPResponse))
	}
	if shell.JSON201.IsWarden {
		return errors.New("a plain shell carries is_warden=true")
	}
	detail, err := d.Client.GetSessionWithResponse(ctx, shell.JSON201.Id)
	if err != nil || detail.JSON200 == nil || detail.JSON200.IsWarden {
		return fmt.Errorf("detail (shell): %w (status %s)", err, status(detail.HTTPResponse))
	}
	state, err := d.Client.GetSessionStateWithResponse(ctx, shell.JSON201.Id)
	if err != nil || state.JSON200 == nil || state.JSON200.Session.IsWarden {
		return fmt.Errorf("state (shell): %w (status %s)", err, status(state.HTTPResponse))
	}
	return nil
}

// credentialLike matches a YAML/JSON line that carries a credential VALUE
// (a non-empty api_key/secret/password/token field) — the shape rule 1
// forbids under ~/.zbot.
var credentialLike = regexp.MustCompile(`(?im)^\s*["']?(api_key|apikey|secret|password|token|access_token)["']?\s*[:=]\s*["']?[^\s"',}]{4,}`)

// firstCredentialLikeLine returns "path:line" for the first credential-like
// line in a file under root (skipping the alaya databases and binaries),
// or "".
func firstCredentialLikeLine(root string) string {
	var hit string
	_ = filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if hit != "" || err != nil || e.IsDir() {
			return nil
		}
		info, err := e.Info()
		if err != nil || info.Size() > 1<<20 || !isTextFile(path) {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if m := credentialLike.FindStringIndex(string(b)); m != nil {
			line := 1 + strings.Count(string(b[:m[0]]), "\n")
			hit = fmt.Sprintf("%s:%d", path, line)
		}
		return nil
	})
	return hit
}

func isTextFile(path string) bool {
	switch filepath.Ext(path) {
	case ".yaml", ".yml", ".json", ".toml", ".env", ".txt", ".md", "":
		return !strings.HasSuffix(path, ".db") && !strings.HasSuffix(path, ".sqlite")
	}
	return false
}
