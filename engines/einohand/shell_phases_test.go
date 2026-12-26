package einohand

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

func TestShellLifecycle(t *testing.T) {
	h := newHarness(t, toolStep("a", "fixture"), toolStep("b", "fixture"), scriptStep{text: "done"})
	h.hooks = &fakeHooks{}
	dir := t.TempDir()
	h.runDir = func(id string) string { return filepath.Join(dir, id) }
	var sockets []string
	h.tools = []domain.Tool{ctxShellTool{fn: func(ctx context.Context, _ string) domain.Result {
		bridge, _ := domain.RunBridgeFrom(ctx)
		sockets = append(sockets, bridge.Socket)
		if len(sockets) == 1 {
			domain.ShellProgressFrom(ctx)(ctx, 10*time.Second)
		}
		return domain.Result{Output: "ok"}
	}}}
	var report domain.TurnReport
	ch, err := h.run(domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r }), "test")
	if err != nil {
		t.Fatal(err)
	}
	ev := drain(t, ch)
	if len(sockets) != 2 || sockets[0] == "" || sockets[0] != sockets[1] {
		t.Fatal("bridge not reused")
	}
	for _, phase := range []domain.Phase{domain.ShellArguments, domain.ToolRouting, domain.PreToolHook, domain.PostToolHook, domain.BridgeSetup, domain.ToolPublication} {
		if report.Phases[phase].Calls != 2 {
			t.Fatal(phase, report.Phases[phase])
		}
	}
	count := 0
	for _, event := range ev {
		if event.Kind == domain.EventAgentStep && strings.Contains(event.Text, "waiting for command completion") {
			count++
		}
	}
	if count != 1 {
		t.Fatal("missing progress")
	}
}

func BenchmarkShellDispatch(b *testing.B) {
	db, err := store.Open(filepath.Join(b.TempDir(), "db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	root, err := db.EnsureSession("fixture", "research")
	if err != nil {
		b.Fatal(err)
	}
	e := New(Deps{Store: db, Hooks: &fakeHooks{}})
	rc := runScope{sessionID: "fixture", execID: root, rundir: b.TempDir(), events: make(chan domain.TimelineEvent, 8), losses: &lossLog{}}
	defer e.closeBridge(root)
	in := driveInput{tools: []domain.Tool{&fakeTool{name: ShellInner}}}
	tc := toolStep("call", "true").calls[0]
	var reports []domain.TurnReport
	ctx := domain.WithTurnObserver(b.Context(), func(r domain.TurnReport) { reports = append(reports, r) })
	b.ResetTimer()
	for i := -1; i < b.N; i++ {
		if i < 0 {
			b.StopTimer()
		}
		turn, owner := domain.BeginTurn(ctx, domain.AgentSession)
		if result := e.executeCall(domain.NextRound(turn, false), rc, in, tc); result.err != "" {
			b.Fatal(result.err)
		}
		owner.Finish(domain.Success)
		for len(rc.events) > 0 {
			<-rc.events
		}
		if i < 0 {
			b.StartTimer()
		}
	}
	b.StopTimer()
	for name, phase := range map[string]domain.Phase{"parse": domain.ShellArguments, "routing": domain.ToolRouting, "bridge": domain.BridgeSetup, "pre": domain.PreToolHook, "post": domain.PostToolHook, "persist": domain.Persistence, "publish": domain.ToolPublication, "wall": domain.ToolCall} {
		var times []int64
		for _, r := range reports[1:] {
			elapsed := r.Phases[phase].Duration
			if name == "wall" {
				elapsed = r.Elapsed
			}
			times = append(times, elapsed.Microseconds())
		}
		slices.Sort(times)
		b.ReportMetric(float64(times[(len(times)-1)/2]), name+"_p50_us")
		b.ReportMetric(float64(times[(len(times)*95-1)/100]), name+"_p95_us")
	}
}
