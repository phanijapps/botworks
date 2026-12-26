package eino

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/zh/domain"
)

// slowOutcomeGen is a model call that stays pending until the test releases
// it and then ends on the test's terms. It ignores its context on purpose,
// like a provider that answers late anyway, so a cancelled run has to
// discard a real late answer rather than an avoided one.
type slowOutcomeGen struct {
	mu       sync.Mutex
	requests int
	entered  chan struct{}
	once     sync.Once
	release  chan struct{}
	outcome  func() (*schema.Message, error)
}

func (g *slowOutcomeGen) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	g.mu.Lock()
	g.requests++
	g.mu.Unlock()
	g.once.Do(func() { close(g.entered) })
	<-g.release
	return g.outcome()
}

func (g *slowOutcomeGen) requestCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.requests
}

// startSlowOutcome runs a goal in the given loop and returns once the run is
// provably inside its pending model call.
func startSlowOutcome(t *testing.T, loop, name string, outcome func() (*schema.Message, error)) (*Adapter, *slowOutcomeGen, string, <-chan domain.TimelineEvent) {
	t.Helper()
	g := &slowOutcomeGen{entered: make(chan struct{}), release: make(chan struct{}), outcome: outcome}
	a := newADKDelegating(t, g, nil)
	if err := a.SetLoop(loop); err != nil {
		t.Fatal(err)
	}
	sid := name + "-" + loop
	ch, err := a.RunGoal(context.Background(), domain.GoalRequest{SessionID: sid, Goal: "goal", Model: "prov/m1"})
	if err != nil {
		t.Fatal(err)
	}
	<-g.entered
	return a, g, sid, ch
}

func assertSingleRequest(t *testing.T, g *slowOutcomeGen) {
	t.Helper()
	if n := g.requestCount(); n != 1 {
		t.Fatalf("model request was repeated: %d", n)
	}
}

func assertNoAssistantRow(t *testing.T, a *Adapter, sid string) {
	t.Helper()
	msgs, _ := a.st.Replay(sid, 0, 50)
	for _, m := range msgs {
		if m.Role == "assistant" {
			t.Fatalf("no assistant row may land after the run ended: %+v", m)
		}
	}
}

func TestCancelDuringSlowModelCallInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			late := func() (*schema.Message, error) {
				return &schema.Message{Role: schema.Assistant, Content: "late answer"}, nil
			}
			a, g, sid, ch := startSlowOutcome(t, loop, "slow-cancel", late)
			if err := a.Cancel(context.Background(), sid); err != nil {
				t.Fatal(err)
			}
			close(g.release)
			events := drainEvents(t, ch)
			for _, evt := range events {
				if strings.Contains(evt.Text, "run completed") || evt.Text == "late answer" {
					t.Fatalf("a cancelled run must not complete or surface the late answer: %+v", evt)
				}
			}
			if _, _, status, _ := a.st.ExecutionUsage(events[0].ExecutionID); status != "cancelled" {
				t.Fatalf("status must be cancelled, got %s", status)
			}
			durable, _ := a.st.Events(sid, "", 50)
			var onRecord bool
			for _, e := range durable {
				if strings.Contains(e.Payload, "run cancelled") {
					onRecord = true
				}
			}
			if !onRecord {
				t.Fatalf("the cancellation must be described durably: %+v", durable)
			}
			assertSingleRequest(t, g)
			assertNoAssistantRow(t, a, sid)
		})
	}
}

func TestProviderFailureDuringSlowModelCallInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			fail := func() (*schema.Message, error) { return nil, errors.New("provider unavailable") }
			a, g, _, ch := startSlowOutcome(t, loop, "slow-failure", fail)
			close(g.release)
			events := drainEvents(t, ch)
			if completed(events) {
				t.Fatal("a failed model call must not complete the run")
			}
			if _, _, status, _ := a.st.ExecutionUsage(events[0].ExecutionID); status != "failed" {
				t.Fatalf("status must be failed, got %s", status)
			}
			var described bool
			for _, evt := range events {
				if strings.Contains(evt.Text, "provider unavailable") {
					described = true
				}
			}
			if !described {
				t.Fatalf("the provider failure must reach the Timeline: %+v", events)
			}
			assertSingleRequest(t, g)
		})
	}
}

func TestEmptyModelResponseDuringSlowCallInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			empty := func() (*schema.Message, error) { return nil, nil }
			a, g, sid, ch := startSlowOutcome(t, loop, "slow-empty", empty)
			close(g.release)
			events := drainEvents(t, ch)
			if completed(events) {
				t.Fatal("an empty model response must not complete the run")
			}
			if _, _, status, _ := a.st.ExecutionUsage(events[0].ExecutionID); status != "failed" {
				t.Fatalf("status must be failed, got %s", status)
			}
			assertSingleRequest(t, g)
			assertNoAssistantRow(t, a, sid)
		})
	}
}
