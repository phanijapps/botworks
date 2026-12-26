package eino

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/zh/domain"
)

type nilChunkFixture struct{}

type nilStreamFixture struct{ nilChunkFixture }

type streamErrorFixture struct {
	cancel context.CancelFunc
	writer **schema.StreamWriter[*schema.Message]
}

func (streamErrorFixture) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	panic("unexpected non-streaming call")
}

func (f streamErrorFixture) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	r, w := schema.Pipe[*schema.Message](1)
	*f.writer = w
	if f.cancel != nil {
		f.cancel()
		return r, nil
	}
	return r, errors.New("provider failed")
}

func TestStreamingModelClosesRejectedStream(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancelled_%t", cancelled), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var writer *schema.StreamWriter[*schema.Message]
			fixture := streamErrorFixture{writer: &writer}
			if cancelled {
				fixture.cancel = cancel
			}
			u := usageModel{BaseModel: fixture, st: newRunState(0)}
			stream, err := u.Stream(ctx, []*schema.Message{schema.UserMessage("goal")})
			if stream != nil || err == nil {
				t.Fatalf("stream=%v err=%v", stream, err)
			}
			if cancelled && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation lost: %v", err)
			}
			if !cancelled && !strings.Contains(err.Error(), "provider failed") {
				t.Fatalf("provider error lost: %v", err)
			}
			defer writer.Close()
			if !writer.Send(&schema.Message{Content: "late"}, nil) {
				t.Fatal("rejected provider stream was not closed")
			}
		})
	}
}

func (nilStreamFixture) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, nil
}

func TestStreamingModelRejectsNilStream(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, noUsageGenerator{}, nil)
	root, err := a.st.EnsureSession("nil-stream", "research")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan domain.TimelineEvent, 16)
	st := newRunState(0)
	telemetry := newExecutionTelemetry(a, events, runInput{sessionID: "nil-stream", execID: root}, st)
	telemetry.slowPending = true
	u := usageModel{BaseModel: nilStreamFixture{}, st: st, telemetry: telemetry}
	stream, err := u.Stream(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	if stream != nil || err == nil || !strings.Contains(err.Error(), "empty stream") {
		t.Fatalf("nil stream returned stream=%v err=%v", stream, err)
	}
	for len(events) > 0 {
		if event := <-events; strings.Contains(event.Text, "A model response was received") {
			t.Fatal("nil stream falsely confirmed a response")
		}
	}
}

type responseChunkFixture struct {
	mode           string
	gotInstruction *atomic.Bool
}

func (responseChunkFixture) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	panic("unexpected non-streaming call")
}

func (f responseChunkFixture) Stream(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	for _, message := range messages {
		if strings.Contains(message.Content, slowSteeringInstruction) {
			f.gotInstruction.Store(true)
		}
	}
	r, w := schema.Pipe[*schema.Message](1)
	switch f.mode {
	case "response":
		w.Send(&schema.Message{Content: "answer"}, nil)
	case "error":
		w.Send(nil, errors.New("provider failed"))
	}
	w.Close()
	return r, nil
}

func TestStreamingSlowInstructionConfirmation(t *testing.T) {
	for _, mode := range []string{"response", "empty", "error"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			a := newADKDelegating(t, noUsageGenerator{}, nil)
			sid := "slow-stream-" + mode
			root, err := a.st.EnsureSession(sid, "research")
			if err != nil {
				t.Fatal(err)
			}
			events := make(chan domain.TimelineEvent, 32)
			st := newRunState(0)
			telemetry := newExecutionTelemetry(a, events, runInput{sessionID: sid, execID: root}, st)
			telemetry.slowPending = true
			var gotInstruction atomic.Bool
			u := usageModel{BaseModel: responseChunkFixture{mode: mode, gotInstruction: &gotInstruction}, st: st, telemetry: telemetry}
			stream, err := u.Stream(t.Context(), []*schema.Message{schema.UserMessage("goal")})
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			for {
				_, err = stream.Recv()
				if err != nil {
					break
				}
			}
			if mode == "error" && !strings.Contains(err.Error(), "provider failed") {
				t.Fatalf("stream error: %v", err)
			}
			if mode != "error" && !errors.Is(err, io.EOF) {
				t.Fatalf("stream end: %v", err)
			}
			confirmed := 0
			for len(events) > 0 {
				if event := <-events; strings.Contains(event.Text, "A model response was received") {
					confirmed++
				}
			}
			want := 0
			if mode == "response" {
				want = 1
			}
			if !gotInstruction.Load() || confirmed != want {
				t.Fatalf("mode %s: confirmations=%d", mode, confirmed)
			}
		})
	}
}

func (nilChunkFixture) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	panic("unexpected non-streaming call")
}

func (nilChunkFixture) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	r, w := schema.Pipe[*schema.Message](1)
	w.Send(nil, nil)
	w.Close()
	return r, nil
}

func TestStreamingNilChunkDoesNotConfirmSlowInstruction(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, noUsageGenerator{}, nil)
	root, err := a.st.EnsureSession("nil-chunk", "research")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan domain.TimelineEvent, 16)
	st := newRunState(0)
	telemetry := newExecutionTelemetry(a, events, runInput{sessionID: "nil-chunk", execID: root}, st)
	telemetry.slowPending = true
	u := usageModel{BaseModel: nilChunkFixture{}, st: st, telemetry: telemetry}
	stream, err := u.Stream(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err = stream.Recv(); err == nil || !strings.Contains(err.Error(), "empty message") {
		t.Fatalf("nil chunk returned %v", err)
	}
	for len(events) > 0 {
		if event := <-events; strings.Contains(event.Text, "A model response was received") {
			t.Fatal("nil chunk falsely confirmed a response")
		}
	}
}

type deadlineStreamFixture struct {
	deadline  chan bool
	blockOpen bool
}

type closeStreamFixture struct {
	second, cancelled chan struct{}
}

func (f *closeStreamFixture) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	panic("unexpected non-streaming call")
}

func (f *closeStreamFixture) Stream(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	r, w := schema.Pipe[*schema.Message](0)
	go func() {
		defer w.Close()
		w.Send(&schema.Message{Content: "first"}, nil)
		// Silent until the test releases a second chunk or the request ends.
		select {
		case <-f.second:
			w.Send(&schema.Message{Content: "second"}, nil)
		case <-ctx.Done():
			close(f.cancelled)
			return
		}
		<-ctx.Done()
		close(f.cancelled)
	}()
	return r, nil
}

func TestStreamingModelCancelsProviderWhenConsumerCloses(t *testing.T) {
	t.Parallel()
	f := &closeStreamFixture{second: make(chan struct{}), cancelled: make(chan struct{})}
	u := usageModel{BaseModel: f, st: newRunState(0)}
	stream, err := u.Stream(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = stream.Recv(); err != nil {
		t.Fatal(err)
	}
	stream.Close()
	// A chunk arriving after the close is still detected on send.
	close(f.second)
	select {
	case <-f.cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("provider context remained active after the closed reader was detected")
	}
}

func (f *deadlineStreamFixture) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	panic("unexpected non-streaming call")
}

func (f *deadlineStreamFixture) Stream(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	_, hasDeadline := ctx.Deadline()
	f.deadline <- hasDeadline
	if f.blockOpen {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	r, w := schema.Pipe[*schema.Message](1)
	go func() {
		<-ctx.Done()
		w.Send(nil, ctx.Err())
		w.Close()
	}()
	return r, nil
}

func TestStreamingModelTimeoutDuringOpen(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, noUsageGenerator{}, nil)
	root, err := a.st.EnsureSession("stream-open-timeout", "research")
	if err != nil {
		t.Fatal(err)
	}
	st := newRunState(0)
	telemetry := newExecutionTelemetry(a, make(chan domain.TimelineEvent, 16), runInput{sessionID: "stream-open-timeout", execID: root, budget: domain.GoalExecutionBudget{ModelTimeoutMS: 40}}, st)
	fixture := &deadlineStreamFixture{deadline: make(chan bool, 1), blockOpen: true}
	u := usageModel{BaseModel: fixture, st: st, telemetry: telemetry}
	_, err = u.Stream(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	var timeout *modelCallTimeout
	if !errors.As(err, &timeout) {
		t.Fatalf("stream open deadline returned %v", err)
	}
}

func TestStreamingModelHonorsExplicitTimeoutWithoutDefault(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "no implicit deadline", true: "explicit deadline"}[explicit], func(t *testing.T) {
			t.Parallel()
			a := newADKDelegating(t, noUsageGenerator{}, nil)
			root, err := a.st.EnsureSession("stream-timeout", "research")
			if err != nil {
				t.Fatal(err)
			}
			budget := domain.GoalExecutionBudget{}
			if explicit {
				budget.ModelTimeoutMS = 40
			}
			st := newRunState(0)
			telemetry := newExecutionTelemetry(a, make(chan domain.TimelineEvent, 16), runInput{sessionID: "stream-timeout", execID: root, budget: budget}, st)
			fixture := &deadlineStreamFixture{deadline: make(chan bool, 1)}
			u := usageModel{BaseModel: fixture, st: st, telemetry: telemetry}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stream, err := u.Stream(ctx, []*schema.Message{schema.UserMessage("goal")})
			if err != nil {
				t.Fatal(err)
			}
			if got := <-fixture.deadline; got != explicit {
				t.Fatalf("provider deadline = %v; explicit = %v", got, explicit)
			}
			if !explicit {
				cancel()
			}
			_, err = stream.Recv()
			if explicit {
				var timeout *modelCallTimeout
				if !errors.As(err, &timeout) {
					t.Fatalf("explicit deadline returned %v", err)
				}
			} else if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation returned %v", err)
			}
		})
	}
}
