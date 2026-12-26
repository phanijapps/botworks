package eino

import (
	"slices"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// TestAnyCombinationWards is the proposal's central guarantee: the
// "wards" slot is OPTIONAL. With no ward provider bound the engine runs a
// goal to completion and offers no ward tools; with one bound (and the
// session hosted in a ward) the same run offers them. Nothing in between
// — an unbound slot is a feature off, never an error.
func TestAnyCombinationWards(t *testing.T) {
	t.Parallel()
	wardNames := []string{"ward_use", "ward_create", "ward_list", "read", "write", "shell"}

	// --- No ward provider: the slot is empty. --------------------------
	t.Run("no wards", func(t *testing.T) {
		t.Parallel()
		a := newDelegatingAdapter(t, &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
			"plain goal": {{content: "done without a ward"}},
		}}}, agentSnap)
		if a.wards != nil {
			t.Fatal("fixture must start with no ward provider")
		}
		events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "no-wards", Goal: "plain goal", Model: "prov/m1"}))
		if !completed(events) {
			t.Fatalf("a goal run with no ward provider must complete: %+v", events)
		}
		if a.ActiveWardName("no-wards") != "" {
			t.Fatal("no provider → no active ward")
		}
		for _, name := range offeredNames(t, a, "no-wards") {
			if slices.Contains(wardNames, name) {
				t.Fatalf("ward tool %q offered with no ward provider bound", name)
			}
		}
		// The ward host is genuinely absent, not a stub: the engine must
		// have run the whole goal without one.
		a.mu.Lock()
		hosted := a.wardHosts["no-wards"]
		a.mu.Unlock()
		if hosted != nil {
			t.Fatalf("a host was created with no provider: %T", hosted)
		}
	})

	// --- A ward provider bound + the session hosted: the plane appears. --
	t.Run("hosted", func(t *testing.T) {
		t.Parallel()
		// The model CALLS a ward tool in the hosted run: the proof that the
		// plane reached the model is the tool row — not a hand-built
		// inventory slice (reviewer P2-13).
		a := newDelegatingAdapter(t, &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
			"hosted goal": {{toolCall: "ward_list", args: `{}`}, {content: "done inside the ward"}},
		}}}, agentSnap)
		vault := newWardVault(t) // a real temp vault with ward "stock-analysis"
		a.SetWardProvider(vault)
		a.SetWardBinder(func(session, ward string) {
			if err := a.st.SetSessionWard(session, ward); err != nil {
				t.Errorf("bind ward: %v", err)
			}
		})
		if err := a.EnsureWard(t.Context(), "hosted", "stock-analysis"); err != nil {
			t.Fatalf("EnsureWard: %v", err)
		}
		events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "hosted", Goal: "hosted goal", Model: "prov/m1"}))
		if !completed(events) {
			t.Fatalf("a hosted goal run must complete: %+v", events)
		}
		if got := a.ActiveWardName("hosted"); got != "stock-analysis" {
			t.Fatalf("active ward = %q, want stock-analysis", got)
		}
		var listRow *domain.ToolCallPayload
		for i := range events {
			if ev := events[i]; ev.ToolCall != nil && ev.ToolCall.Tool == "ward_list" {
				listRow = ev.ToolCall
			}
		}
		if listRow == nil {
			t.Fatal("the hosted run never executed ward_list — the ward plane did not reach the model")
		}
		if listRow.Error != "" || strings.Contains(listRow.Output, "not offered") {
			t.Fatalf("ward_list must execute in a hosted run, got err=%q out=%q", listRow.Error, listRow.Output)
		}
		names := offeredNames(t, a, "hosted")
		for _, want := range wardNames {
			if !slices.Contains(names, want) {
				t.Fatalf("hosted run must offer %q; offered: %v", want, names)
			}
		}
	})
}

// offeredNames reads the model-facing inventory for a session's next run.
func offeredNames(t *testing.T, a *Adapter, sessionID string) []string {
	t.Helper()
	in := runInput{sessionID: sessionID, execID: "exec-root-" + sessionID, agentName: "root", isChild: false}
	a.mu.Lock()
	in.wardHost = a.wardHosts[sessionID]
	a.mu.Unlock()
	if in.wardHost == nil && a.wards != nil {
		in.wardHost = a.wardHost(sessionID)
	}
	in.historyPolicy = &historyPolicy{root: domain.Actor{SessionID: sessionID, ExecutionID: in.execID, Agent: "root", Orchestrator: true}}
	events := make(chan domain.TimelineEvent, 64)
	defer close(events)
	var names []string
	for _, tl := range a.offeredTools(t.Context(), events, in) {
		names = append(names, tl.Def().Name)
	}
	return names
}
