package synthesis

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zbot/shard/engine/providers"
)

// countingWaitingCompleter stays pending like a slow provider and counts how
// often it is asked.
type countingWaitingCompleter struct {
	calls   atomic.Int32
	started chan struct{}
}

func (f *countingWaitingCompleter) ChatCompletion(ctx context.Context, _ providers.Provider, _, _ string, _ []providers.ChatMessage, _ []providers.ChatToolDef) (providers.ChatResponse, error) {
	if f.calls.Add(1) == 1 {
		close(f.started)
	}
	<-ctx.Done()
	return providers.ChatResponse{}, ctx.Err()
}

// Slow observation reports waiting without asking the provider again, and
// cancellation ends the one request that was in flight.
func TestSlowSynthesisMakesOneRequestUntilCancelled(t *testing.T) {
	s, db, _, source := synthesisFixture(t)
	s.SlowObservationMS = 10
	fake := &countingWaitingCompleter{started: make(chan struct{})}
	s.Completer = fake
	id, events, err := s.Start(t.Context(), "s", source, "")
	if err != nil {
		t.Fatal(err)
	}
	<-fake.started
	deadline := time.After(3 * time.Second)
	for waiting := false; !waiting; {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("synthesis ended while the provider was still pending")
			}
			waiting = strings.Contains(event.Text, "still waiting")
		case <-deadline:
			t.Fatal("slow observation was not reported")
		}
	}
	if n := fake.calls.Load(); n != 1 {
		t.Fatalf("model was asked %d times while waiting; want 1", n)
	}
	if !s.Cancel("s") {
		t.Fatal("running synthesis was not cancellable")
	}
	for range events {
	}
	if n := fake.calls.Load(); n != 1 {
		t.Fatalf("model was asked %d times after cancellation; want 1", n)
	}
	if _, _, status, err := db.ExecutionUsage(id); err != nil || status != "cancelled" {
		t.Fatalf("cancelled synthesis status %q: %v", status, err)
	}
}
