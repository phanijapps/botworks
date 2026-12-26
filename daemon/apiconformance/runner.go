package apiconformance

// The runner: what a scenario is and how the suite runs them (the list of
// scenarios stays in scenarios.go).

import (
	"context"
	"testing"
)

// Scenario is one manifest id and its run over the Driver.
type Scenario struct {
	ID  string
	Run func(ctx context.Context, d *Driver) error
	// NeedsVault: the scenario drives the ward routes, which a daemon
	// without a WardVault does not mount (06 Decision 3; 07's daemon binds
	// none — the vault is the product's, agent-jk/08). Skipped, with the
	// reason, on a wards-less daemon.
	NeedsVault bool
	// NeedsNoVault: the inverse — the scenario proves the wards-less
	// configuration itself; skipped on a daemon that has a vault.
	NeedsNoVault bool
	// DaemonOnly: a scenario about the DAEMON's configuration, not a
	// client behaviour — it has no entry in contracts/conformance-
	// scenarios.json (which is per-client coverage: cli, web) and
	// TestManifestCoverage excludes it. wards.unwired is the first.
	DaemonOnly bool
	// ProductOnly: the scenario needs the product — the `karta` client built
	// beside it and the bound vault; the daemon target skips it (30).
	ProductOnly bool
}

// RunAll runs every scenario as a subtest named by id.
func RunAll(ctx context.Context, tb *testing.T, d *Driver) {
	tb.Helper()
	state := probeWards(tb, d)
	for _, s := range Scenarios {
		s := s
		tb.Run(s.ID, func(t *testing.T) {
			switch {
			case s.ProductOnly && Target() != "product":
				t.Skipf("%s: the product's scenario (the karta client beside it, the bound vault); the daemon target skips it", s.ID)
			case s.NeedsVault && state == wardsLess:
				t.Skipf("%s: the daemon binds no ward vault (07 — wards are the product's, agent-jk/08); the ward routes are not mounted", s.ID)
			case s.NeedsNoVault && state == wardsVaulted:
				t.Skipf("%s: the daemon has a ward vault; the wards-less configuration is not under test", s.ID)
			}
			if err := s.Run(ctx, d); err != nil {
				t.Fatalf("%s: %v", s.ID, err)
			}
		})
	}
}
