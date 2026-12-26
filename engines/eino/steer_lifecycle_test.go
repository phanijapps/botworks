package eino

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/zh/domain"
)

// lifecycleGen gates each model request so a test can observe steering and
// observation records while a request is provably in flight. The first
// request returns a tool call so steering queues for the following request.
type lifecycleGen struct {
	mu       sync.Mutex
	requests int
	tooled   chan struct{}
	first    chan struct{}
	inFlight chan struct{}
	answer   chan struct{}
	fail     bool
}

func (g *lifecycleGen) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	g.mu.Lock()
	g.requests++
	n := g.requests
	g.mu.Unlock()
	if n == 1 {
		close(g.tooled)
		select {
		case <-g.first:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "c1", Type: "function", Function: schema.FunctionCall{Name: "probe", Arguments: `{}`}}}}, nil
	}
	close(g.inFlight)
	select {
	case <-g.answer:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if g.fail {
		return nil, errors.New("provider failure after dispatch")
	}
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func lifecycleAdapter(t *testing.T, loop string, g chatGenerator) *Adapter {
	t.Helper()
	a := newADKDelegating(t, g, nil)
	a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "probe", out: "small"}}}
	a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 20000 })})
	if err := a.SetLoop(loop); err != nil {
		t.Fatal(err)
	}
	return a
}

// steeringStatuses reads the durable steering lifecycle for a session in order.
func steeringStatuses(t *testing.T, a *Adapter, sid string) []string {
	t.Helper()
	rows, err := a.st.Events(sid, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	var statuses []string
	for _, row := range rows {
		var event domain.TimelineEvent
		if err := json.Unmarshal([]byte(row.Payload), &event); err != nil {
			t.Fatal(err)
		}
		if event.Steering != nil {
			statuses = append(statuses, event.Steering.Status)
		}
	}
	return statuses
}

func TestSteeringLifecycleIsRecordedInOrderInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, outcome := range []string{"confirmed", "provider-failure", "cancelled-in-flight", "explicit-deadline"} {
			t.Run(loop+"/"+outcome, func(t *testing.T) {
				g := &lifecycleGen{tooled: make(chan struct{}), first: make(chan struct{}), inFlight: make(chan struct{}), answer: make(chan struct{}), fail: outcome == "provider-failure"}
				a := lifecycleAdapter(t, loop, g)
				sid := "steer-lifecycle-" + loop
				budget := domain.GoalExecutionBudget{}
				if outcome == "explicit-deadline" {
					// Comfortably longer than the steer's own write, so only the
					// pending second request outlives it.
					budget.ModelTimeoutMS = 250
				}
				events := mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1", Budget: budget})
				<-g.tooled
				if _, err := a.Steer(context.Background(), sid, "STEER-ME lifecycle"); err != nil {
					t.Fatal(err)
				}
				close(g.first)
				<-g.inFlight
				// The request carrying the instruction has left; the in-flight
				// record is durable before the provider has answered.
				if got := strings.Join(steeringStatuses(t, a, sid), ","); got != "queued,dispatched" {
					t.Fatalf("in-flight lifecycle = %q; want queued,dispatched", got)
				}
				switch outcome {
				case "cancelled-in-flight":
					if err := a.Cancel(context.Background(), sid); err != nil {
						t.Fatal(err)
					}
				case "explicit-deadline":
					// Left pending: the explicit deadline ends the request.
				default:
					close(g.answer)
				}
				drainEvents(t, events)
				want := "queued,dispatched,confirmed"
				if outcome != "confirmed" {
					want = "queued,dispatched,unknown"
				}
				if got := strings.Join(steeringStatuses(t, a, sid), ","); got != want {
					t.Fatalf("final lifecycle = %q; want %q", got, want)
				}
			})
		}
	}
}

// slowPhaseGen keeps every request pending until released.
type slowPhaseGen struct {
	entered chan struct{}
	release chan struct{}
}

func (g *slowPhaseGen) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	close(g.entered)
	select {
	case <-g.release:
		return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSlowObservationTypesWaitingPhaseInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &slowPhaseGen{entered: make(chan struct{}), release: make(chan struct{})}
			a := lifecycleAdapter(t, loop, g)
			sid := "slow-phase-" + loop
			events := mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1", Budget: domain.GoalExecutionBudget{SlowObservationMS: 20}})
			<-g.entered
			sawWaiting := false
			// Every emitted duration key must exist in the contract's
			// ExecutionPhaseDurations (additionalProperties: false).
			checkKeys := func(ev domain.TimelineEvent) {
				if ev.ExecutionTelemetry == nil {
					return
				}
				for name := range ev.ExecutionTelemetry.PhaseDurationsMS {
					switch name {
					case "queued", "running", "model", "waiting", "tool":
					default:
						t.Fatalf("phase duration %q is not in the contract", name)
					}
				}
			}
			deadline := time.After(3 * time.Second)
			for !sawWaiting {
				select {
				case ev, ok := <-events:
					if !ok {
						t.Fatal("run ended while the model was pending")
					}
					checkKeys(ev)
					if ev.ExecutionTelemetry != nil && ev.ExecutionTelemetry.Phase == "waiting" {
						sawWaiting = true
					}
				case <-deadline:
					t.Fatal("the slow request was not reported as waiting")
				}
			}
			close(g.release)
			remaining := drainEvents(t, events)
			var last string
			for _, ev := range remaining {
				checkKeys(ev)
				if ev.ExecutionTelemetry != nil {
					last = ev.ExecutionTelemetry.Phase
				}
			}
			if last != "completed" {
				t.Fatalf("run must finish after waiting, last phase %q", last)
			}
			if !completed(append([]domain.TimelineEvent{}, remaining...)) {
				t.Fatal("a slow request that was answered must complete the run")
			}
		})
	}
}
