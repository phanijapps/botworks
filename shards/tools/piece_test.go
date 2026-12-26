package tools_test

import (
	"context"
	"testing"
	"time"
	"zbot/shard/tools/mcp"

	"zbot/zh/compose"
	"zbot/zh/domain"

	"zbot/shard/tools"
)

// mountTools mounts the tools shard against an (optionally empty)
// registry binding — the only place the shard is imported, and only to
// mount it.
func mountTools(t *testing.T, p *compose.Plate, reg *compose.Slot[map[string]domain.MCPSpec], specs map[string]domain.MCPSpec) (*compose.Slot[domain.Provider], *compose.PieceState) {
	t.Helper()
	slot := compose.NewSlot[domain.Provider](p)
	ps := p.Mount(&tools.Piece{Slot: slot, Registry: reg, Log: func(string, ...any) {}})
	if _, err := reg.Provide(p.Root(), specs); err != nil {
		t.Fatal(err)
	}
	return slot, ps
}

// TestNoMCPConfiguredStillActivates: the spec — an empty registry yields
// the core tools only.
func TestNoMCPConfiguredStillActivates(t *testing.T) {
	p := compose.New()
	reg := compose.NewSlot[map[string]domain.MCPSpec](p)
	_, ps := mountTools(t, p, reg, map[string]domain.MCPSpec{})
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "tools") })
	waitActive(t, ps)
}

// TestConsumerGetsToolsThroughTheSlotWithNoShardImport: the thesis.
func TestConsumerGetsToolsThroughTheSlotWithNoShardImport(t *testing.T) {
	p := compose.New()
	reg := compose.NewSlot[map[string]domain.MCPSpec](p)
	slot, _ := mountTools(t, p, reg, map[string]domain.MCPSpec{})
	c := &consumer{slot: slot, loaded: make(chan struct{})}
	p.Mount(c)
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "tools") })
	select {
	case <-c.loaded:
	case <-time.After(3 * time.Second):
		t.Fatal("consumer never activated: tools never arrived through the slot")
	}
	names := toolNames(c.got)
	if !names["clock.now"] || !names["echo"] || len(c.got) != 2 {
		t.Fatalf("consumer's tools via slot: %v", names)
	}
}

// TestUnmountWithdrawsTheSlot: the binding is a scope effect; the
// consumer returns to Sleeping when the shard leaves.
func TestUnmountWithdrawsTheSlot(t *testing.T) {
	p := compose.New()
	reg := compose.NewSlot[map[string]domain.MCPSpec](p)
	slot, ps := mountTools(t, p, reg, map[string]domain.MCPSpec{})
	c := &consumer{slot: slot, loaded: make(chan struct{})}
	cps := p.Mount(c)
	waitActive(t, ps)
	<-c.loaded
	if err := p.Unmount(context.Background(), "tools"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := slot.Get(); ok {
		t.Fatal("slot still bound after unmount")
	}
	deadline := time.Now().Add(3 * time.Second)
	for cps.State() != compose.Sleeping && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if cps.State() != compose.Sleeping {
		t.Fatalf("consumer is %s after the tools shard left", cps.State())
	}
}

// TestMisconfiguredMountFailsLoudly: no registry slot is a bug to report.
func TestMisconfiguredMountFailsLoudly(t *testing.T) {
	p := compose.New()
	slot := compose.NewSlot[domain.Provider](p)
	ps := p.Mount(&tools.Piece{Slot: slot, Registry: nil, Log: func(string, ...any) {}})
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "tools") })
	deadline := time.Now().Add(3 * time.Second)
	for ps.State() != compose.Failed && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if ps.State() != compose.Failed {
		t.Fatalf("state %s, want failed (misconfiguration reported)", ps.State())
	}
}

// TestPiecePublishesExecutorSlotAndWithdrawsItOnUnmount (07): the optional
// ExecutorSlot publishes the live executor beside the "tools" plane — for
// composers that need its capabilities — and the piece's undo withdraws
// BOTH bindings and closes the executor.
func TestPiecePublishesExecutorSlotAndWithdrawsItOnUnmount(t *testing.T) {
	t.Parallel()
	p := compose.New()
	registrySlot := compose.NewSlot[map[string]domain.MCPSpec](p)
	toolsSlot := compose.NewSlot[domain.Provider](p)
	execSlot := compose.NewSlot[*mcp.Executor](p)
	// A fixed roster with no servers: the executor starts nothing, so
	// this observes the bindings and the undo, not a child process.
	ps := p.Mount(&tools.Piece{Slot: toolsSlot, Registry: registrySlot, ExecutorSlot: execSlot, Log: func(string, ...any) {}})
	if _, err := registrySlot.Provide(p.Root(), map[string]domain.MCPSpec{}); err != nil {
		t.Fatal(err)
	}
	if err := ps.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	x, _, ok := execSlot.Get()
	if !ok || x == nil {
		t.Fatal("ExecutorSlot was not published")
	}
	if err := p.Unmount(context.Background(), tools.SlotName); err != nil {
		t.Fatal(err)
	}
	if _, _, stillTools := toolsSlot.Get(); stillTools {
		t.Fatal("the tools binding survived Unmount")
	}
	if _, _, stillExec := execSlot.Get(); stillExec {
		t.Fatal("the executor binding survived Unmount")
	}
	// Close is idempotent (the undo ran it once; a second call is safe).
	x.Close()
}
