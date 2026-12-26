package eino

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/zh/domain"
)

type failedSlowModel struct{}

type emptySlowModel struct{ failedSlowModel }

func (emptySlowModel) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	return nil, nil
}

func (failedSlowModel) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	return nil, errors.New("provider failed")
}

func (failedSlowModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("provider failed")
}

func TestSlowInstructionIsNotConfirmedForNilModelResponse(t *testing.T) {
	for _, mode := range []string{"legacy", "adk"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			a := newADKDelegating(t, noUsageGenerator{}, nil)
			sid := "slow-nil-response-" + mode
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			events := make(chan domain.TimelineEvent, 32)
			st := newRunState(0)
			tracker := newExecutionTelemetry(a, events, runInput{sessionID: sid, execID: root}, st)
			tracker.slowPending = true
			messages := []*schema.Message{schema.UserMessage("goal")}
			if mode == "legacy" {
				_, err = (&telemetryGenerator{inner: emptySlowModel{}, tracker: tracker}).Generate(t.Context(), messages)
			} else {
				_, err = (&usageModel{BaseModel: emptySlowModel{}, st: st, telemetry: tracker}).Generate(t.Context(), messages)
			}
			if err == nil || !strings.Contains(err.Error(), "empty response") {
				t.Fatalf("nil response returned %v", err)
			}
			for len(events) > 0 {
				if event := <-events; strings.Contains(event.Text, "A model response was received") {
					t.Fatal("nil response falsely confirmed steering")
				}
			}
		})
	}
}

func TestSlowInstructionIsNotReplayedAfterProviderFailure(t *testing.T) {
	for _, mode := range []string{"legacy", "adk-generate", "adk-stream"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			a := newADKDelegating(t, noUsageGenerator{}, nil)
			sid := "slow-provider-failure-" + mode
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			events := make(chan domain.TimelineEvent, 32)
			st := newRunState(0)
			tracker := newExecutionTelemetry(a, events, runInput{sessionID: sid, execID: root}, st)
			tracker.slowPending = true
			messages := []*schema.Message{schema.UserMessage("goal")}
			switch mode {
			case "legacy":
				_, err = (&telemetryGenerator{inner: failedSlowModel{}, tracker: tracker}).Generate(t.Context(), messages)
			case "adk-generate":
				_, err = (&usageModel{BaseModel: failedSlowModel{}, st: st, telemetry: tracker}).Generate(t.Context(), messages)
			case "adk-stream":
				_, err = (&usageModel{BaseModel: failedSlowModel{}, st: st, telemetry: tracker}).Stream(t.Context(), messages)
			}
			if err == nil || !strings.Contains(err.Error(), "provider failed") {
				t.Fatalf("provider error: %v", err)
			}
			tracker.mu.Lock()
			pending := tracker.slowPending
			tracker.mu.Unlock()
			if pending {
				t.Fatal("ambiguous delivery was automatically queued again")
			}
			for len(events) > 0 {
				if event := <-events; strings.Contains(event.Text, "A model response was received") {
					t.Fatal("failure falsely confirmed a response")
				}
			}
		})
	}
}

func TestSlowInstructionRemainsQueuedWhenAdmissionFails(t *testing.T) {
	for _, mode := range []string{"legacy", "adk-generate", "adk-stream"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			a := newADKDelegating(t, noUsageGenerator{}, agentSnap)
			sid := "slow-denied-" + mode
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			policy := &historyPolicy{agent: "researcher", names: map[string]struct{}{"read": {}}}
			in := runInput{sessionID: sid, execID: root, historyPolicy: policy}
			st := newRunState(0)
			events := make(chan domain.TimelineEvent, 32)
			tracker := newExecutionTelemetry(a, events, in, st)
			tracker.slowPending = true
			messages := []*schema.Message{schema.UserMessage("goal")}
			switch mode {
			case "legacy":
				_, err = (&telemetryGenerator{inner: noUsageGenerator{}, tracker: tracker}).Generate(t.Context(), messages)
			case "adk-generate":
				_, err = (&usageModel{BaseModel: nilChunkFixture{}, st: st, telemetry: tracker}).Generate(t.Context(), messages)
			case "adk-stream":
				_, err = (&usageModel{BaseModel: nilChunkFixture{}, st: st, telemetry: tracker}).Stream(t.Context(), messages)
			}
			if err == nil {
				t.Fatal("policy admission unexpectedly succeeded")
			}
			tracker.mu.Lock()
			pending := tracker.slowPending
			tracker.mu.Unlock()
			if !pending {
				t.Fatal("instruction was lost before provider dispatch")
			}
			notice := false
			for len(events) > 0 {
				if event := <-events; strings.Contains(event.Text, "remains available only if this run makes another request") {
					notice = true
				}
			}
			if !notice {
				t.Fatal("unadmitted request was not reported")
			}
		})
	}
}

func TestSlowModelQueuesSteeringUntilNextRequest(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			g := &steerGen{tooled: make(chan struct{}), release: make(chan struct{})}
			a := steerAdapter(t, g)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "slow-" + loop
			events := mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "Original goal", Model: "prov/m1", Budget: domain.GoalExecutionBudget{SlowObservationMS: 20}})
			<-g.tooled
			queued := false
			deadline := time.After(3 * time.Second)
			for !queued {
				select {
				case ev, ok := <-events:
					if !ok {
						t.Fatal("run ended while model was waiting")
					}
					if strings.Contains(ev.Text, "progress instruction is queued") {
						queued = true
					}
				case <-deadline:
					t.Fatal("slow observation not reported")
				}
			}
			g.mu.Lock()
			calls := len(g.requests)
			g.mu.Unlock()
			if calls != 1 {
				t.Fatalf("request was replayed: %d", calls)
			}
			close(g.release)
			remaining := drainEvents(t, events)
			found, response := false, false
			for _, ev := range remaining {
				if strings.Contains(ev.Text, "Progress instruction prepared") {
					if !strings.Contains(ev.Text, "dispatch is not yet confirmed") {
						t.Fatalf("preparation event implies delivery: %q", ev.Text)
					}
					found = true
				}
				if strings.Contains(ev.Text, "A model response was received for the request containing the progress instruction") {
					response = true
				}
			}
			if !found {
				t.Fatal("preparation event missing")
			}
			if !response {
				t.Fatal("response confirmation missing")
			}
			req := g.request(1)
			hasNudge := false
			for _, msg := range req {
				if strings.Contains(msg.Content, slowSteeringInstruction) {
					hasNudge = true
				}
			}
			if !hasNudge {
				t.Fatal("next request did not receive steering")
			}
			rows, err := a.st.Events(sid, "", 200)
			if err != nil {
				t.Fatal(err)
			}
			durable := false
			for _, row := range rows {
				if strings.Contains(row.Payload, "progress instruction is queued") {
					durable = true
				}
			}
			if !durable {
				t.Fatal("queued event missing from replay")
			}
		})
	}
}

func TestSlowObserverCancellationDoesNotWaitForLockedDatabase(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, noUsageGenerator{}, nil)
	root, err := a.st.EnsureSession("locked-observer", "research")
	if err != nil {
		t.Fatal(err)
	}
	locker, err := sql.Open("sqlite", a.st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = locker.Close() })
	if _, err = locker.Exec(`BEGIN IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	locked := true
	t.Cleanup(func() {
		if locked {
			_, _ = locker.Exec(`ROLLBACK`)
		}
	})
	tracker := newExecutionTelemetry(a, make(chan domain.TimelineEvent, 4), runInput{sessionID: "locked-observer", execID: root, budget: domain.GoalExecutionBudget{SlowObservationMS: 10}}, newRunState(0))
	stop := tracker.observeSlowModel(t.Context())
	deadline := time.Now().Add(time.Second)
	for {
		tracker.mu.Lock()
		pending := tracker.slowPending
		tracker.mu.Unlock()
		if pending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("observer did not activate")
		}
		time.Sleep(time.Millisecond)
	}
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		_, _ = locker.Exec(`ROLLBACK`)
		locked = false
		<-done
		t.Fatal("observer stop waited on locked database")
	}
	_, _ = locker.Exec(`ROLLBACK`)
	locked = false
}

func TestSlowSteeringDoesNotCauseContextOverflow(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, noUsageGenerator{}, nil)
	root, err := a.st.EnsureSession("tight-steer", "research")
	if err != nil {
		t.Fatal(err)
	}
	tracker := newExecutionTelemetry(a, make(chan domain.TimelineEvent, 8), runInput{sessionID: "tight-steer", execID: root}, newRunState(0))
	tracker.slowPending = true
	msgs := []*schema.Message{schema.UserMessage("Keep this exact instruction.")}
	candidate := append(append([]*schema.Message(nil), msgs...), schema.UserMessage(slowSteeringInstruction))
	limit := 0
	for n := 1; n < 1000; n++ {
		if checkModelRequest("p/m", n, msgs, nil) == nil && checkModelRequest("p/m", n, candidate, nil) != nil {
			limit = n
			break
		}
	}
	if limit == 0 {
		t.Fatal("test could not find a tight context limit")
	}
	got, _, err := tracker.prepareSlowRequest(t.Context(), "p/m", limit, msgs, nil)
	if err != nil || len(got) != len(msgs) {
		t.Fatalf("optional steering blocked request: %v %d", err, len(got))
	}
	tracker.mu.Lock()
	pending := tracker.slowPending
	tracker.mu.Unlock()
	if !pending {
		t.Fatal("deferred steering was lost")
	}
}

type slowStreamFixture struct {
	reader   *schema.StreamReader[*schema.Message]
	requests [][]*schema.Message
}

func (f *slowStreamFixture) Stream(_ context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	f.requests = append(f.requests, append([]*schema.Message(nil), msgs...))
	return f.reader, nil
}
func (f *slowStreamFixture) Generate(_ context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	f.requests = append(f.requests, append([]*schema.Message(nil), msgs...))
	return &schema.Message{Role: schema.Assistant, Content: "finished"}, nil
}

func TestSlowStreamingModelQueuesSteeringWithoutInterruptingStream(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, noUsageGenerator{}, nil)
	root, err := a.st.EnsureSession("slow-stream", "research")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan domain.TimelineEvent, 16)
	st := newRunState(0)
	tracker := newExecutionTelemetry(a, events, runInput{sessionID: "slow-stream", execID: root, budget: domain.GoalExecutionBudget{SlowObservationMS: 20}}, st)
	reader, writer := schema.Pipe[*schema.Message](2)
	fixture := &slowStreamFixture{reader: reader}
	u := usageModel{BaseModel: fixture, st: st, telemetry: tracker}
	stream, err := u.Stream(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	if err != nil {
		t.Fatal(err)
	}
	queued := false
	deadline := time.After(2 * time.Second)
	for !queued {
		select {
		case ev := <-events:
			queued = strings.Contains(ev.Text, "progress instruction is queued")
		case <-deadline:
			t.Fatal("slow stream was not observed")
		}
	}
	writer.Send(&schema.Message{Role: schema.Assistant, Content: "partial"}, nil)
	writer.Close()
	chunk, err := stream.Recv()
	if err != nil || chunk.Content != "partial" {
		t.Fatalf("stream interrupted: %+v %v", chunk, err)
	}
	if _, err = stream.Recv(); !errors.Is(err, io.EOF) {
		t.Fatalf("stream ending: %v", err)
	}
	if _, err = u.Generate(t.Context(), []*schema.Message{schema.UserMessage("next turn")}); err != nil {
		t.Fatal(err)
	}
	if len(fixture.requests) != 2 || !strings.Contains(fixture.requests[1][len(fixture.requests[1])-1].Content, slowSteeringInstruction) {
		t.Fatalf("steering missing: %+v", fixture.requests)
	}
}
