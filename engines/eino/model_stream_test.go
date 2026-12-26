package eino

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// burstStreamFixture emits a fixed burst of chunks, then either ends the
// stream or goes silent until its request context is released.
type burstStreamFixture struct {
	chunks   int
	holdOpen bool
	ctxDone  chan struct{}
}

func (f *burstStreamFixture) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	panic("unexpected non-streaming call")
}

func (f *burstStreamFixture) Stream(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	r, w := schema.Pipe[*schema.Message](0)
	go func() {
		for i := 0; i < f.chunks; i++ {
			if w.Send(&schema.Message{Content: fmt.Sprintf("chunk-%d", i)}, nil) {
				return
			}
		}
		if !f.holdOpen {
			w.Close()
		}
		<-ctx.Done()
		close(f.ctxDone)
		if f.holdOpen {
			w.Close()
		}
	}()
	return r, nil
}

func (f *burstStreamFixture) awaitRelease(t *testing.T) {
	t.Helper()
	select {
	case <-f.ctxDone:
	case <-time.After(2 * time.Second):
		t.Fatal("provider context outlived its consumer")
	}
}

func TestStreamingModelReleasesSilentProviderWhenConsumerCloses(t *testing.T) {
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
	// The consumer leaves while the provider has nothing more to say.
	stream.Close()
	select {
	case <-f.cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("provider context outlived its silent stream")
	}
	select {
	case <-f.second:
		t.Fatal("cancellation depended on a chunk the test never released")
	default:
	}
}

func TestStreamingModelBackpressureKeepsOrderAndHidesProbes(t *testing.T) {
	t.Parallel()
	f := &burstStreamFixture{chunks: 4, ctxDone: make(chan struct{})}
	u := usageModel{BaseModel: f, st: newRunState(0)}
	stream, err := u.Stream(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < f.chunks; i++ {
		// Idle past the probe interval so a liveness probe queues behind the
		// real chunk in the full buffer.
		time.Sleep(streamProbeInterval + 40*time.Millisecond)
		msg, err := stream.Recv()
		if err != nil {
			t.Fatalf("chunk %d: %v", i, err)
		}
		if want := fmt.Sprintf("chunk-%d", i); msg.Content != want {
			t.Fatalf("chunk %d = %q; want %q", i, msg.Content, want)
		}
	}
	if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
		t.Fatalf("stream end = %v; want EOF", err)
	}
	f.awaitRelease(t)
}

func TestStreamingModelReleasesProviderWhenConsumerClosesUnderBackpressure(t *testing.T) {
	t.Parallel()
	f := &burstStreamFixture{chunks: 3, holdOpen: true, ctxDone: make(chan struct{})}
	u := usageModel{BaseModel: f, st: newRunState(0)}
	stream, err := u.Stream(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = stream.Recv(); err != nil {
		t.Fatal(err)
	}
	// The pump is blocked sending into a full buffer; the provider has already
	// finished its burst and is silent.
	stream.Close()
	f.awaitRelease(t)
}

func TestStreamingModelCopiesHideProbesAndReleaseWhenAllClose(t *testing.T) {
	t.Parallel()
	f := &burstStreamFixture{chunks: 3, holdOpen: true, ctxDone: make(chan struct{})}
	u := usageModel{BaseModel: f, st: newRunState(0)}
	stream, err := u.Stream(t.Context(), []*schema.Message{schema.UserMessage("goal")})
	if err != nil {
		t.Fatal(err)
	}
	// The ADK copies the model stream; each copy must see exactly the real
	// chunks, and closing every copy must release a provider gone silent.
	copies := stream.Copy(2)
	errs := make([]error, len(copies))
	var wg sync.WaitGroup
	for i, copy := range copies {
		wg.Add(1)
		go func(i int, c *schema.StreamReader[*schema.Message]) {
			defer wg.Done()
			defer c.Close()
			for k := 0; k < f.chunks; k++ {
				time.Sleep(streamProbeInterval + 40*time.Millisecond) // a probe lands before each read
				msg, err := c.Recv()
				if err != nil {
					errs[i] = fmt.Errorf("copy %d chunk %d: %w", i, k, err)
					return
				}
				if want := fmt.Sprintf("chunk-%d", k); msg.Content != want {
					errs[i] = fmt.Errorf("copy %d chunk %d = %q; want %q", i, k, msg.Content, want)
					return
				}
			}
		}(i, copy)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	f.awaitRelease(t)
}
