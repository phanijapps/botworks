package einohand

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/wardtest"
	"zbot/zh/domain"
)

type controlledShell struct {
	launched         atomic.Int32
	ready            chan struct{}
	release          chan struct{}
	failStart        bool
	waitErr, stopErr error
}

func (s *controlledShell) Def() domain.Def { return domain.Def{Name: ShellInner} }
func (s *controlledShell) Exec(ctx context.Context, _ string) domain.Result {
	job := domain.ManagedProcessFrom(ctx)
	if job == nil {
		return domain.Result{Err: errors.New("unmanaged command")}
	}
	err := job.Start(ctx, func() error {
		if s.failStart {
			return errors.New("start failed")
		}
		s.launched.Add(1)
		return nil
	})
	if err != nil {
		return domain.Result{Err: err}
	}
	if err = job.Started(); err != nil {
		return domain.Result{Err: err}
	}
	if s.ready != nil {
		close(s.ready)
		select {
		case <-ctx.Done():
			job.Waited(ctx.Err(), ctx.Err())
			return domain.Result{Failed: true}
		case <-s.release:
		}
	}
	job.Waited(s.waitErr, s.stopErr)
	return domain.Result{Output: "fixture output", Failed: s.waitErr != nil}
}

func managedFixture(t *testing.T, shell domain.Tool) (*harness, jobTool) {
	t.Helper()
	h := newHarness(t)
	h.agent = &registry.AgentSpec{Name: "new-observer", Type: registry.AgentWard, Ward: "observatory", RegistrationID: "fixture"}
	h.tools = []domain.Tool{shell}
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
	if err := h.st.CreateResearchSession("owner", "fixture", h.agent.Name, h.agent.Ward); err != nil {
		t.Fatal(err)
	}
	id, err := h.st.EnsureSession("owner", "research")
	if err != nil {
		t.Fatal(err)
	}
	rc := runScope{sessionID: "owner", execID: id, agent: h.agent.Name, ward: h.agent.Ward, losses: &lossLog{}, events: make(chan domain.TimelineEvent, 16)}
	return h, jobTool{engine: e, scope: rc, shell: shell, attempt: "attempt", registration: "fixture"}
}

func TestManagedJobDuplicateAndCancellation(t *testing.T) {
	shell := &controlledShell{ready: make(chan struct{}), release: make(chan struct{})}
	h, tool := managedFixture(t, shell)
	ctx := withCallID(t.Context(), "invocation")
	const raw = `{"command":"printf fixture"}`
	result := make(chan domain.Result, 1)
	go func() { result <- tool.Exec(ctx, raw) }()
	select {
	case <-shell.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("missing launch")
	}
	accepted := <-tool.scope.events
	started := <-tool.scope.events
	id := accepted.ManagedJob.ID
	if started.ManagedJob.Status != domain.JobRunning || accepted.ManagedJob.Status != domain.JobAccepted {
		t.Fatal("missing lifecycle")
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			res := tool.Exec(ctx, raw)
			if !strings.Contains(res.Output, id) || !res.Failed {
				t.Error("duplicate was not a pending receipt")
			}
		})
	}
	wg.Wait()
	if shell.launched.Load() != 1 {
		t.Fatal(shell.launched.Load())
	}
	if res := tool.Exec(ctx, `{"command":"different"}`); !strings.Contains(res.Output, "denied") {
		t.Fatal("changed payload accepted")
	}
	for _, cancel := range []bool{true, false} {
		if _, err := h.engine.ManagedJob("another", id, cancel); !errors.Is(err, domain.ErrJobUnavailable) {
			t.Fatal(err)
		}
	}
	h.agent.Tools = []string{"read"}
	if _, err := h.engine.ManagedJob("owner", id, true); !errors.Is(err, domain.ErrJobUnavailable) {
		t.Fatal("revoked access")
	}
	h.agent.Tools = nil
	if err := h.st.SetSessionWard("owner", "another"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.engine.ManagedJob("owner", id, true); !errors.Is(err, domain.ErrJobUnavailable) {
		t.Fatal("cross-ward access")
	}
	if err := h.st.SetSessionWard("owner", h.agent.Ward); err != nil {
		t.Fatal(err)
	}
	got, err := h.engine.ManagedJob("owner", id, true)
	if err != nil || got.Status != domain.JobCancelling {
		t.Fatal(got, err)
	}
	if r := <-result; !r.Failed {
		t.Fatal(r)
	}
	got, err = h.engine.ManagedJob("owner", id, true)
	if err != nil || got.Status != domain.JobCancelled || got.Sequence != 4 {
		t.Fatal(got, err)
	}
	if len(h.engine.jobs) != 0 {
		t.Fatal("active job leaked")
	}
}

func TestManagedJobOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		shell        *controlledShell
	}{
		{"success", domain.JobSucceeded, &controlledShell{}},
		{"start", domain.JobFailed, &controlledShell{failStart: true}},
		{"exit", domain.JobFailed, &controlledShell{waitErr: errors.New("nonzero")}},
		{"deadline", domain.JobTimedOut, &controlledShell{waitErr: context.Canceled, stopErr: context.DeadlineExceeded}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, tool := managedFixture(t, tc.shell)
			ctx := withCallID(t.Context(), "call")
			result := tool.Exec(ctx, `{"command":"printf fixture"}`)
			id := (<-tool.scope.events).ManagedJob.ID
			got, err := h.engine.ManagedJob("owner", id, false)
			if err != nil || got.Status != tc.status || result.Failed != (tc.status != domain.JobSucceeded) {
				t.Fatal(got, err, result)
			}
			if again := tool.Exec(ctx, `{"command":"printf fixture"}`); !strings.Contains(again.Output, id) {
				t.Fatal("missing receipt")
			}
			if tc.shell.launched.Load() > 1 {
				t.Fatal("relaunched")
			}
			if !tc.shell.failStart {
				tool.attempt = "new"
				if got := tool.Exec(ctx, `{"command":"printf fixture"}`); strings.Contains(got.Output, id) || tc.shell.launched.Load() != 2 {
					t.Fatal(got)
				}
			}
		})
	}
}

func TestManagedJobAdmission(t *testing.T) {
	shell := &controlledShell{}
	h, tool := managedFixture(t, shell)
	for _, raw := range []string{`{"command":"one","command":"two"}`, `{"command":"one","timeout_seconds":0}`, `{"command":"one","unknown":true}`, `{"command":"karta help"}`} {
		if res := tool.Exec(withCallID(t.Context(), "call"), raw); !strings.Contains(res.Output, "invalid_input") {
			t.Fatal(res)
		}
	}
	h.engine.deps.Hooks = &fakeHooks{decisions: map[string]domain.HookDecision{ShellInner: {Action: domain.HookBlock}}}
	if res := tool.Exec(withCallID(t.Context(), "blocked"), `{"command":"echo fixture"}`); !strings.Contains(res.Output, "denied") {
		t.Fatal(res)
	}
	if len(tool.scope.events) != 1 || (<-tool.scope.events).Kind != domain.EventHookDecision || shell.launched.Load() != 0 {
		t.Fatal("refused job launched")
	}
}

func TestManagedJobCancelExitRace(t *testing.T) {
	for i := range 12 {
		shell := &controlledShell{ready: make(chan struct{}), release: make(chan struct{})}
		h, tool := managedFixture(t, shell)
		result := make(chan domain.Result, 1)
		go func() { result <- tool.Exec(withCallID(t.Context(), fmt.Sprint(i)), `{"command":"fixture"}`) }()
		<-shell.ready
		id := (<-tool.scope.events).ManagedJob.ID
		close(shell.release)
		if _, err := h.engine.ManagedJob("owner", id, true); err != nil {
			t.Fatal(err)
		}
		r := <-result
		got, err := h.engine.ManagedJob("owner", id, false)
		if err != nil || !got.Terminal() || r.Failed != (got.Status == domain.JobCancelled) {
			t.Fatal(got, err)
		}
		events, err := h.st.Events("owner", "", 10)
		if err != nil || int64(len(events)) != got.Sequence {
			t.Fatal(err, len(events), got)
		}
	}
}

func TestManagedJobBridgeAndRedaction(t *testing.T) {
	shell := &controlledShell{}
	h, tool := managedFixture(t, shell)
	tool.scope.rundir = t.TempDir()
	ctx := withCallID(t.Context(), "script-id")
	bridge, err := h.engine.bridgeFor(ctx, tool.scope, []domain.Tool{tool, shell}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.engine.closeBridge(tool.scope.execID)
	if offered(bridge.inv, managedJobName) || strings.Contains(helpText(bridge.inv, nil), "job run") {
		t.Fatal("job exposed to script")
	}
	if res := h.engine.resolveBash(ctx, tool.scope, bridge.inv, nil, toolArgs(jobExample)); res.code != CodeNotOffered || shell.launched.Load() != 0 {
		t.Fatal(res)
	}
	res := h.engine.resolveBash(ctx, tool.scope, []domain.Tool{tool, shell}, nil, toolArgs(jobExample))
	if res.err != "" || !strings.Contains(res.output, "fixture output") {
		t.Fatal(res)
	}
	if res.recovery == nil || res.recovery() == "" {
		t.Fatal("missing authorization for the current request")
	}
	h.agent.Tools = []string{"read"}
	if res.recovery() != "" {
		t.Fatal("revoked output still available")
	}
	h.engine.recordCall(ctx, tool.scope, "script-id", res)
	rows, err := h.st.Replay("owner", 0, 10)
	if err != nil || len(rows) != 1 || strings.Contains(rows[0].Content, "fixture output") || strings.Contains(rows[0].Content, "printf") {
		t.Fatal("tool body retained", err)
	}
	events, err := h.st.Events("owner", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == string(domain.EventToolCall) && (strings.Contains(event.Payload, "fixture output") || strings.Contains(event.Payload, events[0].ID)) {
			t.Fatal("private telemetry")
		}
	}
}

func TestManagedJobCancelBeforeConfirmation(t *testing.T) {
	shell := &controlledShell{}
	h, tool := managedFixture(t, shell)
	identity, err := h.engine.deps.WardHost("owner").SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	tool.shell = earlyExitShell{t: t, engine: h.engine}
	result := tool.Exec(withCallID(t.Context(), "call"), `{"command":"fixture"}`)
	id := (<-tool.scope.events).ManagedJob.ID
	job, err := h.engine.ManagedJob("owner", id, false)
	if err != nil || job.Status != domain.JobSucceeded || result.Failed || identity.Ward != "observatory" {
		t.Fatal(job, result, err)
	}
}

type earlyExitShell struct {
	t      *testing.T
	engine *Engine
}

func (s earlyExitShell) Def() domain.Def { return domain.Def{Name: ShellInner} }
func (s earlyExitShell) Exec(ctx context.Context, _ string) domain.Result {
	job := domain.ManagedProcessFrom(ctx)
	if err := job.Start(ctx, func() error { return nil }); err != nil {
		s.t.Fatal(err)
	}
	id := job.(*activeJob).receipt.ID
	if _, err := s.engine.ManagedJob("owner", id, true); err != nil {
		s.t.Fatal(err)
	}
	if !errors.Is(job.Started(), context.Canceled) {
		s.t.Fatal("confirmation should stop")
	}
	job.Waited(nil, ctx.Err())
	return domain.Result{}
}

func TestManagedJobIntentRedaction(t *testing.T) {
	for _, family := range []string{"job run", "'job' run", "\"job run\"", "j\\ob run"} {
		command := strings.Replace(jobExample, "job run", family, 1)
		parsed, err := Parse(command)
		if err != nil || parsed.Verb != "job run" {
			t.Fatal(err)
		}
		step := toolStep("original", command)
		msg := &schema.Message{Role: schema.Assistant, ToolCalls: step.calls}
		history := surfaceHistoryMessage(msg)
		if history.ToolCalls[0].ID != "original" || strings.Contains(history.ToolCalls[0].Function.Arguments, "printf") || !strings.Contains(msg.ToolCalls[0].Function.Arguments, "printf") {
			t.Fatal("intent was not safely copied")
		}
		step = toolStep("refused", command+" && echo extra")
		history = surfaceHistoryMessage(&schema.Message{Role: schema.Assistant, ToolCalls: step.calls})
		if history.ToolCalls[0].ID != "refused" || strings.Contains(history.ToolCalls[0].Function.Arguments, "printf") {
			t.Fatal("malformed job retained its command")
		}
	}
}

func TestManagedJobLocationClaims(t *testing.T) {
	shell := &controlledShell{}
	_, tool := managedFixture(t, shell)
	tool.shell = locationClaimShell{shell}
	res := tool.Exec(withCallID(t.Context(), "test"), `{"command":"fixture"}`)
	if res.Failed || strings.Contains(res.Output, "private.log") || !strings.Contains(res.Output, "unavailable") {
		t.Fatal(res)
	}
}

type locationClaimShell struct{ *controlledShell }

func (s locationClaimShell) Exec(ctx context.Context, args string) domain.Result {
	res := s.controlledShell.Exec(ctx, args)
	res.Output += "\n[output summarized; full output saved to private.log]\n"
	return res
}
