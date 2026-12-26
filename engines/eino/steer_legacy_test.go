package eino

import (
	"context"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/zh/domain"
)

// twoRunGen finishes its first run only when released and records every
// request, so a follow-up run can be checked for leaked instructions.
type twoRunGen struct {
	mu       sync.Mutex
	requests [][]*schema.Message
	started  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (g *twoRunGen) Generate(_ context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	g.mu.Lock()
	g.requests = append(g.requests, msgs)
	first := len(g.requests) == 1
	g.mu.Unlock()
	if first {
		g.once.Do(func() { close(g.started) })
		<-g.release
	}
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (g *twoRunGen) requestsAfterFirst() [][]*schema.Message {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([][]*schema.Message(nil), g.requests[1:]...)
}

func legacySteerAdapter(t *testing.T, g chatGenerator) *Adapter {
	t.Helper()
	a := newADKDelegating(t, g, nil)
	a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "probe", out: "small"}}}
	a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 20000 })})
	if err := a.SetLoop(LoopLegacy); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestLegacySteerAtFinalCallIsUndeliveredAndNotReplayed(t *testing.T) {
	t.Parallel()
	const sid = "legacy-steer-final"
	g := &twoRunGen{started: make(chan struct{}), release: make(chan struct{})}
	a := legacySteerAdapter(t, g)
	events := mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "initial goal", Model: "prov/m1"})
	<-g.started
	if _, err := a.Steer(t.Context(), sid, "retain this pending instruction"); err != nil {
		t.Fatal(err)
	}
	close(g.release)
	drainEvents(t, events)
	if got := strings.Join(steeringStatuses(t, a, sid), ","); got != "queued,undelivered" {
		t.Fatalf("a steer queued behind the final call must end undelivered, got %q", got)
	}
	// A follow-up run on the same session must not receive it.
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "follow-up goal", Model: "prov/m1"}))
	for i, req := range g.requestsAfterFirst() {
		for _, m := range req {
			if strings.Contains(m.Content, "retain this pending instruction") {
				t.Fatalf("undelivered steering entered a later run (request %d)", i)
			}
		}
	}
}

func TestLegacySteersDeliverInOrderWithoutProviderSwitch(t *testing.T) {
	t.Parallel()
	const sid = "legacy-steer-order"
	g := &steerGen{tooled: make(chan struct{}), release: make(chan struct{})}
	a := legacySteerAdapter(t, g)
	go func() {
		<-g.tooled
		for _, text := range []string{"STEER-FIRST", "STEER-SECOND"} {
			if _, err := a.Steer(context.Background(), sid, text); err != nil {
				t.Errorf("steer: %v", err)
			}
		}
		close(g.release)
	}()
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))

	req := g.request(1) // the request after the tool round
	first, second, tool := -1, -1, -1
	for i, m := range req {
		if m.Role == schema.Tool && tool < 0 {
			tool = i
		}
		if strings.Contains(m.Content, "STEER-FIRST") {
			first = i
		}
		if strings.Contains(m.Content, "STEER-SECOND") {
			second = i
		}
	}
	if first < 0 || second < 0 || first > second || (tool >= 0 && first < tool) {
		t.Fatalf("steering must land in order after the tool result: tool=%d first=%d second=%d", tool, first, second)
	}
	if got := strings.Join(steeringStatuses(t, a, sid), ","); got != "queued,queued,dispatched,dispatched,confirmed,confirmed" {
		t.Fatalf("both instructions must be recorded in order through confirmation, got %q", got)
	}
	// Steering never changes which provider or model answers.
	msgs, _ := a.st.Replay(sid, 0, 100)
	var provider, modelID string
	for _, m := range msgs {
		if m.Role != "assistant" {
			continue
		}
		if provider == "" {
			provider, modelID = m.Provider, m.Model
		}
		if m.Provider != provider || m.Model != modelID {
			t.Fatalf("steering switched the provider: %s/%s after %s/%s", m.Provider, m.Model, provider, modelID)
		}
	}
	if provider == "" || modelID == "" {
		t.Fatal("assistant rows must record the provider and model that answered")
	}
}

func TestSlowInstructionCarriesBoundedOriginalGoal(t *testing.T) {
	t.Parallel()
	if slowInstructionFor("  ") != slowSteeringInstruction {
		t.Fatal("an empty goal must leave the generic progress check unchanged")
	}
	multibyte := strings.Repeat("目", 1000)
	got := slowInstructionFor("  " + multibyte + "  ")
	prefix := slowSteeringInstruction + "\n\nOriginal goal of this run (do not drift): "
	if !strings.HasPrefix(got, prefix) {
		t.Fatalf("instruction must keep the progress check and name the original goal: %q", got)
	}
	excerpt := strings.TrimPrefix(got, prefix)
	if !utf8.ValidString(excerpt) || len(excerpt) > slowGoalExcerptBytes || excerpt != multibyte[:len(excerpt)] {
		t.Fatalf("excerpt must be a rune-safe prefix of the goal within %d bytes (got %d bytes)", slowGoalExcerptBytes, len(excerpt))
	}
}

// A steer that makes the next request too large is refused before the provider
// is involved, so it must never be recorded as dispatched: it ends undelivered
// in both loops, and the provider is not asked at all for that request.
func TestSteerRefusedBeforeDispatchEndsUndeliveredInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &steerGen{tooled: make(chan struct{}), release: make(chan struct{})}
			a := newADKDelegating(t, g, nil)
			a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "probe", out: "small"}}}
			a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 1500 })})
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "steer-refused-" + loop
			go func() {
				<-g.tooled
				if _, err := a.Steer(context.Background(), sid, strings.Repeat("x", 20000)); err != nil {
					t.Errorf("steer: %v", err)
				}
				close(g.release)
			}()
			drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
			if got := strings.Join(steeringStatuses(t, a, sid), ","); got != "queued,undelivered" {
				t.Fatalf("a request refused before dispatch must end undelivered, got %q", got)
			}
			g.mu.Lock()
			calls := len(g.requests)
			g.mu.Unlock()
			if calls != 1 {
				t.Fatalf("the overflowing request must be refused before the provider; %d model calls", calls)
			}
		})
	}
}
