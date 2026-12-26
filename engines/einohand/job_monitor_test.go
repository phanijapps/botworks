package einohand

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/wardtest"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

type monitoringShell struct {
	samples  int
	finished time.Time
}

func (s *monitoringShell) Def() domain.Def { return domain.Def{Name: ShellInner} }
func (s *monitoringShell) Exec(ctx context.Context, _ string) domain.Result {
	job := domain.ManagedProcessFrom(ctx)
	if err := job.Start(ctx, func() error { return nil }); err != nil {
		return domain.Result{Err: err}
	}
	active := job.(*activeJob)
	now := active.created
	active.clock = func() time.Time { return now }
	if err := job.Started(); err != nil {
		return domain.Result{Err: err}
	}
	for i := 1; i <= s.samples; i++ {
		now = now.Add(time.Millisecond)
		job.Progress(int64(i))
		job.Progress(int64(i))
	}
	s.finished = time.Now()
	job.Waited(nil, nil)
	return domain.Result{Output: "result verified"}
}

// Each synthetic turn must deliver the actual tool result to the provider
// before the final answer. The polling control explicitly spends three
// additional requests on status reads.
func TestManagedMonitoring(t *testing.T) {
	for _, tc := range []struct {
		name           string
		samples, polls int
	}{
		{"silent", 0, 0}, {"burst", 4000, 0}, {"poll-control", 0, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shell := &monitoringShell{samples: tc.samples}
			var script []scriptStep
			for range tc.polls {
				script = append(script, toolStep("status", "karta memory recall status"))
			}
			script = append(script, toolStep("work", jobExample), scriptStep{react: func(msgs []*schema.Message) *schema.Message {
				if !strings.Contains(msgs[len(msgs)-1].Content, "result verified") {
					return &schema.Message{Role: schema.Assistant, Content: "missing result"}
				}
				return &schema.Message{Role: schema.Assistant, Content: "verified"}
			}})
			h := newHarness(t)
			h.tools = []domain.Tool{shell, &fakeTool{name: "memory_recall", out: "pending"}}
			h.agent = &registry.AgentSpec{Name: "new-observer", Type: registry.AgentWard, Ward: "observatory"}
			h.bus = eventbus.New(eventbus.WithBuffer(2))
			t.Cleanup(h.bus.Close)
			e := h.start()
			vault, err := wardtest.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			host := vault.NewHost()
			if _, err := host.(interface {
				Create(context.Context, string, string) (*domain.WardView, error)
			}).Create(t.Context(), h.agent.Ward, "research"); err != nil {
				t.Fatal(err)
			}
			e.deps.WardHost = func(string) domain.WardHost { return host }
			var latency, elapsed []int64
			var events int
			var estimate int64
			for i := -1; i < 30; i++ {
				sid := fmt.Sprintf("fixture-%d", i)
				if err := h.st.CreateResearchSession(sid, "fixture", h.agent.Name, h.agent.Ward); err != nil {
					t.Fatal(err)
				}
				h.model = &fakeModel{script: script}
				var report domain.TurnReport
				ctx, cancel := context.WithCancel(domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r }))
				sub := h.bus.Subscribe(ctx, sid)
				var notified time.Time
				e.publish = func(ctx context.Context, ev domain.TimelineEvent) error {
					if ev.ManagedJob != nil && ev.ManagedJob.Terminal() {
						notified = time.Now()
					}
					return h.bus.Publish(ctx, ev)
				}
				start := time.Now()
				ch, err := e.RunGoal(ctx, domain.GoalRequest{SessionID: sid, Agent: h.agent.Name, Goal: "Run the local fixture", Model: "fake/m"})
				if err != nil {
					t.Fatal(err)
				}
				evs := drain(t, ch)
				wall := time.Since(start)
				cancel()
				if report.Outcome != domain.Success || int(report.Rounds) != 2+tc.polls || int(report.Tools) != 1+tc.polls || notified.IsZero() || len(sub.Events()) > 2 || sub.OverflowCount() == 0 {
					t.Fatal("workload mismatch", report.Rounds, report.Tools)
				}
				rows, err := h.st.Replay(sid, 0, 50)
				if err != nil || rows[len(rows)-1].Content != "verified" {
					t.Fatal("missing answer", err)
				}
				var n int
				var last int64
				for _, ev := range evs {
					if ev.ManagedJob != nil {
						n++
						if ev.ManagedJob.Status == domain.JobRunning && ev.ManagedJob.Sequence > 2 && ev.ManagedJob.ElapsedMS-last < 1000 {
							t.Fatal("progress too frequent")
						}
						if ev.ManagedJob.Status == domain.JobRunning {
							last = ev.ManagedJob.ElapsedMS
						}
						if ev.ManagedJob.Terminal() && ev.ManagedJob.OutputBytes != int64(tc.samples) {
							t.Fatal("lost output count")
						}
					}
				}
				if n != 3+tc.samples/1000 {
					t.Fatal("unexpected event count", n)
				}
				if i >= 0 {
					events = n
					estimate = report.Estimate
					elapsed = append(elapsed, wall.Microseconds())
					latency = append(latency, notified.Sub(shell.finished).Microseconds())
				}
			}
			slices.Sort(elapsed)
			slices.Sort(latency)
			t.Logf("samples=%d polls=%d events=%d estimated=%d wall_p50_us=%d wall_p95_us=%d notify_p50_us=%d notify_p95_us=%d", tc.samples, tc.polls, events, estimate, elapsed[14], elapsed[28], latency[14], latency[28])
		})
	}
}
