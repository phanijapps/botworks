package wardtools

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/modelrouting"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// TestToolsPlaneAgainstTheRealVault (08, reviewer P0): the plane a host
// hands out must WORK — every tool built with the vault it needs. The
// first cut built Use/Create without it and panicked on the first
// ward_use; no conformance scenario calls a tool, so only this test
// could see it. Exercised exactly as the engine and the chat recipe
// consume it: host.Tools(), each tool's Exec against a real vault.
func TestToolsPlaneAgainstTheRealVault(t *testing.T) {
	host, _ := newTestHost(t)
	wt := host.Tools()
	if wt.Use == nil || wt.Create == nil || wt.Index == nil || wt.List == nil || wt.Write == nil || wt.Shell == nil || len(wt.Read) == 0 {
		t.Fatalf("the plane must carry every kind: %+v", wt)
	}
	ctx := context.Background()
	if res := wt.Use.Exec(ctx, `{"name":"stock-analysis"}`); res.Err != nil {
		t.Fatalf("ward_use through Tools(): %v", res.Err)
	}
	if view := host.Active(); view == nil || view.Name != "stock-analysis" {
		t.Fatalf("ward_use must host the ward: %+v", view)
	}
	if res := wt.Create.Exec(ctx, `{"name":"fresh-ward","archetype":"generic"}`); res.Err != nil {
		t.Fatalf("ward_create through Tools(): %v", res.Err)
	}
	if view := host.Active(); view == nil || view.Name != "fresh-ward" {
		t.Fatalf("ward_create must host the new ward: %+v", view)
	}
	if res := wt.Index.Exec(ctx, `{}`); res.Err != nil || !strings.Contains(res.Output, "stock-analysis") || !strings.Contains(res.Output, "fresh-ward") {
		t.Fatalf("the roster tool must list both wards: %v %q", res.Err, res.Output)
	}
	if res := wt.Write.Exec(ctx, `{"path":"notes.md","content":"hello"}`); res.Err != nil {
		t.Fatalf("write: %v", res.Err)
	}
	if res := wt.Read[0].Exec(ctx, `{"path":"notes.md"}`); res.Err != nil || !strings.Contains(res.Output, "hello") {
		t.Fatalf("read back: %v %q", res.Err, res.Output)
	}
	if ok, err := host.Exists("notes.md"); err != nil || !ok {
		t.Fatalf("Exists (the handoff check): %v %v", ok, err)
	}
	if section := host.ActiveSection(); !strings.Contains(section, "ACTIVE WARD: fresh-ward") {
		t.Fatalf("ActiveSection: %q", section)
	}
	if local, err := host.LocalOnlyWard("fresh-ward"); err != nil || local {
		t.Fatalf("LocalOnlyWard: %v %v", local, err)
	}
	if _, err := host.LocalOnlyTemplate("no-such-archetype"); !errors.Is(err, domain.ErrUnknownWardArchetype) {
		t.Fatalf("LocalOnlyTemplate(unknown): %v", err)
	}
}

// TestGuardedPlaneIsTheChatPlanesPath: the chat recipe wraps ward_use and
// ward_create in modelrouting.NewWardGuard over host.Tools(); that exact
// composition must execute (it is what the quick chat offers).
func TestGuardedPlaneIsTheChatPlanesPath(t *testing.T) {
	host, _ := newTestHost(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	catalog := providers.NewCatalog()
	wt := host.Tools()
	guarded := []domain.Tool{
		modelrouting.NewWardGuard(wt.Use, host, db, "default", modelrouting.ResolvedLocalModel(catalog)(providers.Provider{Name: "p"}, "m"), false),
		modelrouting.NewWardGuard(wt.Create, host, db, "default", modelrouting.ResolvedLocalModel(catalog)(providers.Provider{Name: "p"}, "m"), true),
		wt.Index,
	}
	cases := []struct {
		name string
		tool domain.Tool
		args string
	}{
		{"ward_use", guarded[0], `{"name":"stock-analysis"}`},
		{"ward_create", guarded[1], `{"name":"fresh-ward","archetype":"generic"}`},
		{"wards", guarded[2], `{}`},
	}
	for _, tc := range cases {
		if res := tc.tool.Exec(context.Background(), tc.args); res.Err != nil {
			t.Fatalf("%s through the guard: %v", tc.name, res.Err)
		}
	}
}
