package eino

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/zh/domain"
)

func TestSteerPersistenceFailurePreventsDelivery(t *testing.T) {
	t.Parallel()
	q := NewSteerQueues()
	q.Push("s", "first", "first instruction")
	q.Push("s", "second", "second instruction")
	state := &adk.ChatModelAgentState{Messages: []*schema.Message{schema.UserMessage("original")}}
	var emitted bool
	mw := &steerMW{queues: q, session: "s", persist: func(msgs []steeringEntry) error {
		if len(msgs) != 2 {
			t.Fatalf("batch length: %d", len(msgs))
		}
		return errors.New("disk unavailable")
	}, emit: func(domain.TimelineEventKind, string) { emitted = true }}
	_, got, err := mw.BeforeModelRewriteState(t.Context(), state, nil)
	if err == nil || !strings.Contains(err.Error(), "no steering was delivered") {
		t.Fatalf("expected visible persistence failure, got %v", err)
	}
	if got != state || len(state.Messages) != 1 || emitted {
		t.Fatalf("failed batch was delivered or reported as delivered: %+v", state.Messages)
	}
	entries := q.Drain("s")
	if len(entries) != 2 || entries[0].id != "first" || entries[1].id != "second" {
		t.Fatal("failed batch must remain available for undelivered outcomes")
	}
}

// steerGen records every request the model receives. Turn 1 runs a tool;
// turn 2 signals (so the test can steer between turns), waits for the
// steer to be queued, then answers. nil `tooled` = never wait (a run that
// is steered before it starts, or not at all).
type steerGen struct {
	mu       sync.Mutex
	requests [][]*schema.Message
	tooled   chan struct{}
	release  chan struct{}
}

type finishingSteerGen struct {
	started chan struct{}
	release chan struct{}
}

func (g *finishingSteerGen) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	close(g.started)
	select {
	case <-g.release:
		return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSteerQueuedAtFinalCallIsRecoverableAndNotReplayed(t *testing.T) {
	t.Parallel()
	const sid = "steer-final"
	g := &finishingSteerGen{started: make(chan struct{}), release: make(chan struct{})}
	a := newADKDelegating(t, g, nil)
	events := mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "initial goal", Model: "prov/m1"})
	<-g.started
	if _, err := a.Steer(t.Context(), sid, "retain this pending instruction"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	queue := a.steerTargets[sid].queue
	a.mu.Unlock()
	records, err := a.st.Events(sid, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range records {
		if strings.Contains(event.Payload, `"status":"queued","text":"retain this pending instruction"`) {
			found = true
		}
	}
	if !found {
		t.Fatal("accepted steering must be recoverable before delivery")
	}
	close(g.release)
	drainEvents(t, events)
	if a.steers.Len(queue) != 0 {
		t.Fatal("undelivered steering must not enter a later run")
	}
	records, err = a.st.Events(sid, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	var queuedID, undeliveredID string
	for _, event := range records {
		var payload domain.TimelineEvent
		if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil || payload.Steering == nil {
			continue
		}
		switch payload.Steering.Status {
		case "queued":
			queuedID = payload.Steering.SubmissionID
		case "undelivered":
			undeliveredID = payload.Steering.SubmissionID
		}
	}
	if queuedID == "" || queuedID != undeliveredID {
		t.Fatalf("missing correlated undelivered outcome: queued=%q undelivered=%q", queuedID, undeliveredID)
	}
}

func TestSteerIsRejectedWhenQueuedEventCannotBeSaved(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	root, err := a.st.EnsureSession("steer-unavailable", "research")
	if err != nil {
		t.Fatal(err)
	}
	a.registerSteerAdmission("steer-unavailable", func() {}, &goalAdmission{}, root, "root")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.Steer(ctx, "steer-unavailable", "not accepted"); err == nil {
		t.Fatal("steering must not be accepted if its queued event cannot be saved")
	}
	if a.steers.Len(steerQueueKey("steer-unavailable", a.admissions["steer-unavailable"])) != 0 {
		t.Fatal("failed acceptance must not leave a queued message")
	}
}

func TestFailedSteerPreparationRecordsUndelivered(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	const sid = "steer-preparation-failure"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	gate := &goalAdmission{}
	a.registerSteerAdmission(sid, func() {}, gate, root, "root")
	if _, err := a.Steer(t.Context(), sid, "must remain visible"); err != nil {
		t.Fatal(err)
	}
	mw := &steerMW{queues: a.steers, session: sid, queue: steerQueueKey(sid, gate), persist: func([]steeringEntry) error { return errors.New("disk failure") }}
	if _, _, err := mw.BeforeModelRewriteState(t.Context(), &adk.ChatModelAgentState{}, nil); err == nil {
		t.Fatal("failed persistence must prevent delivery")
	}
	a.releaseSteerAdmission(t.Context(), runInput{sessionID: sid, execID: root, admission: gate})
	events, err := a.st.Events(sid, "", 20)
	if err != nil || len(events) != 2 {
		t.Fatalf("steering lifecycle events: %+v, %v", events, err)
	}
	var first, last domain.TimelineEvent
	if err := json.Unmarshal([]byte(events[0].Payload), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(events[1].Payload), &last); err != nil {
		t.Fatal(err)
	}
	if first.Steering == nil || last.Steering == nil || last.Steering.Status != "undelivered" || first.Steering.SubmissionID != last.Steering.SubmissionID {
		t.Fatalf("uncorrelated steering lifecycle: %+v, %+v", first.Steering, last.Steering)
	}
}

func TestOlderRunCleanupKeepsNewerSteering(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	const sid = "overlap-steer"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	oldGate, newGate := &goalAdmission{}, &goalAdmission{}
	a.registerSteerAdmission(sid, func() {}, oldGate, root, "root")
	a.registerSteerAdmission(sid, func() {}, newGate, root, "root")
	if _, err := a.Steer(t.Context(), sid, "belongs to newer run"); err != nil {
		t.Fatal(err)
	}
	a.releaseSteerAdmission(t.Context(), runInput{sessionID: sid, admission: oldGate})
	if !a.IsLive(sid) || a.steers.Len(steerQueueKey(sid, newGate)) != 1 {
		t.Fatal("older cleanup removed the newer run or its steering")
	}
	a.releaseSteerAdmission(t.Context(), runInput{sessionID: sid, execID: root, admission: newGate})
}

func (g *steerGen) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	g.mu.Lock()
	g.requests = append(g.requests, msgs)
	n := len(g.requests)
	g.mu.Unlock()
	if n == 1 {
		// Announce the tool round on the way OUT of turn 1 so the test can
		// steer while the tool executes — before turn 2's BeforeModel hook.
		if g.tooled != nil {
			close(g.tooled)
			<-g.release // wait until the test has queued its steer
		}
		return &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "c1", Type: "function", Function: schema.FunctionCall{Name: "probe", Arguments: `{}`}}}}, nil
	}
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (g *steerGen) request(i int) []*schema.Message {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.requests[i]
}

func steerAdapter(t *testing.T, g *steerGen) *Adapter {
	t.Helper()
	a := newADKDelegating(t, g, nil)
	a.toolProv = &liveProvider{ts: []domain.Tool{namedTool{name: "probe", out: "small"}}}
	a.SetRunOptions(RunOptions{InputBudget: fixedBudget(func(_, _ string) int { return 20000 })})
	return a
}

// TestSteerLandsBeforeTheNextModelCall: a message queued while a run is
// between turns is injected as a USER message at the end of the next
// request — AFTER the tool results — and is visible to the model there.
func TestSteerLandsBeforeTheNextModelCall(t *testing.T) {
	t.Parallel()
	const sid = "steer-mid"
	g := &steerGen{tooled: make(chan struct{}), release: make(chan struct{})}
	a := steerAdapter(t, g)
	go func() {
		<-g.tooled
		if _, err := a.Steer(context.Background(), sid, "STEER-ME narrow to FY13"); err != nil {
			t.Errorf("steer: %v", err)
		}
		close(g.release)
	}()
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))

	req := g.request(1) // the call AFTER the tool round
	var sawTool, sawSteer = -1, -1
	for i, m := range req {
		if m.Role == schema.Tool && sawTool < 0 {
			sawTool = i
		}
		if m.Role == schema.User && strings.Contains(m.Content, "STEER-ME") {
			sawSteer = i
		}
	}
	if sawSteer < 0 {
		t.Fatal("steer was not injected into the next model call")
	}
	if sawTool >= 0 && sawSteer < sawTool {
		t.Fatalf("steer landed before the tool result (user %d < tool %d)", sawSteer, sawTool)
	}
}

// TestSteerPersistsInTheTranscript: the injected message is a real user
// row — unlike the transient nudge, which is stripped after one call.
func TestSteerPersistsInTheTranscript(t *testing.T) {
	t.Parallel()
	const sid = "steer-persist"
	g := &steerGen{tooled: make(chan struct{}), release: make(chan struct{})}
	a := steerAdapter(t, g)
	go func() {
		<-g.tooled
		_, _ = a.Steer(context.Background(), sid, "STEER-PERSIST please narrow to FY13")
		close(g.release)
	}()
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: sid, Model: "prov/m1"}))
	rows, _ := a.st.Replay(sid, 0, 100)
	var found bool
	for _, r := range rows {
		if r.Role == "user" && strings.Contains(r.Content, "STEER-PERSIST") {
			found = true
		}
	}
	if !found {
		t.Fatal("steer must persist as a user row in the transcript")
	}
	events, err := a.st.Events(sid, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	linked := false
	var submissionID, dispatchedID string
	for _, event := range events {
		var payload domain.TimelineEvent
		if json.Unmarshal([]byte(event.Payload), &payload) == nil && payload.Steering != nil {
			if payload.Steering.Status == "queued" {
				submissionID = payload.Steering.SubmissionID
			}
			if payload.Steering.Status == "dispatched" {
				dispatchedID = payload.Steering.SubmissionID
			}
		}
		if !strings.Contains(event.Payload, `"status":"queued"`) {
			continue
		}
		for _, row := range rows {
			if row.ID == event.ID && strings.Contains(row.Content, "STEER-PERSIST") {
				linked = true
			}
		}
	}
	if !linked {
		t.Fatal("transcript row must retain the queued submission ID")
	}
	if submissionID == "" || dispatchedID != submissionID {
		t.Fatalf("successful model response must correlate to the submission: queued=%q dispatched=%q", submissionID, dispatchedID)
	}
}

// TestSteerRefusesWithoutLiveRun: a message can never be queued against
// an idle session (2026-12-01: a queued probe drained into a goal started
// minutes later and the model stopped on the garbage). The caller gets
// ErrNoLiveRun and sends a normal turn instead.
func TestSteerRefusesWithoutLiveRun(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	n, err := a.Steer(context.Background(), "idle-session", "continue")
	if !errors.Is(err, ErrNoLiveRun) || n != 0 {
		t.Fatalf("idle steer must be refused with ErrNoLiveRun: %d %v", n, err)
	}
	if a.steers.Len("idle-session") != 0 {
		t.Fatal("refused steer must not be queued")
	}
}

func TestSteerRejectsBlank(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	if _, err := a.Steer(context.Background(), "s", "   "); err == nil {
		t.Fatal("blank steer must be rejected")
	}
	if _, err := a.Steer(context.Background(), "", "x"); err == nil {
		t.Fatal("missing session must be rejected")
	}
}
