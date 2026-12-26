package embeddingpiece

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"zbot/shard/memory/alaya"
	"zbot/zh/compose"
	"zbot/zh/eventbus"
)

func waitState(t *testing.T, ps *compose.PieceState, want compose.State) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for ps.State() != want {
		if time.Now().After(deadline) {
			t.Fatalf("embeddings piece: state %s, want %s (err %v)", ps.State(), want, ps.Err())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// logger collects the piece's log lines for assertions.
type logger struct {
	mu    sync.Mutex
	lines []string
}

func (l *logger) log(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, strings.TrimSpace(fmt.Sprintf(format, args...)))
}

func (l *logger) joined() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// TestUnprovisionedMachineIsOffNotFailed: the defining property. A home
// with no model cache yields a piece that is ACTIVE, publishing "off" with
// the cold-cache reason — never a Failed load, never a download.
func TestUnprovisionedMachineIsOffNotFailed(t *testing.T) {
	p := compose.New()
	mem := compose.NewSlot[*alaya.System](p)
	out := compose.NewSlot[alaya.EmbeddingStatus](p)
	log := &logger{}
	ps := p.Mount(&Piece{Slots: Slots{Memory: mem}, Slot: out, Home: t.TempDir(), Model: "BAAI/bge-small-en-v1.5", Log: log.log})
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "embeddings") })

	sys, _ := alaya.OpenInMemory(eventbus.New())
	t.Cleanup(func() { _ = sys.Close() })
	d, _ := mem.Provide(p.Root(), sys)
	defer d()

	waitState(t, ps, compose.Active)
	status, _, ok := out.Get()
	if !ok {
		t.Fatal("status not published")
	}
	if status.Producer != alaya.EmbeddingsOff {
		t.Fatalf("producer = %q on an unprovisioned machine, want off", status.Producer)
	}
	if status.Reason != alaya.EmbeddingsColdCache {
		t.Fatalf("reason = %q, want the cold-cache code (the canonical 'run setup')", status.Reason)
	}
	if status.Model != "BAAI/bge-small-en-v1.5" {
		t.Fatalf("status lost the model name: %+v", status)
	}
	if !strings.Contains(log.joined(), "cold cache") {
		t.Fatal("the operator was not told why the producer is off")
	}
}

// TestSleepsUntilMemoryIsLive: the piece Needs memory.
func TestSleepsUntilMemoryIsLive(t *testing.T) {
	p := compose.New()
	mem := compose.NewSlot[*alaya.System](p)
	out := compose.NewSlot[alaya.EmbeddingStatus](p)
	log := &logger{}
	ps := p.Mount(&Piece{Slots: Slots{Memory: mem}, Slot: out, Home: t.TempDir(), Model: "m", Log: log.log})
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "embeddings") })
	time.Sleep(20 * time.Millisecond)
	if ps.State() != compose.Sleeping {
		t.Fatalf("state %s without memory, want sleeping", ps.State())
	}
	if _, _, ok := out.Get(); ok {
		t.Fatal("published a status without memory")
	}
	sys, _ := alaya.OpenInMemory(eventbus.New())
	t.Cleanup(func() { _ = sys.Close() })
	d, _ := mem.Provide(p.Root(), sys)
	defer d()
	waitState(t, ps, compose.Active)
	if _, _, ok := out.Get(); !ok {
		t.Fatal("status not published once memory is live")
	}
}

// TestReformsWhenMemoryIsReplaced: a replaced memory system re-runs the
// preconditions against it.
func TestReformsWhenMemoryIsReplaced(t *testing.T) {
	p := compose.New()
	mem := compose.NewSlot[*alaya.System](p)
	out := compose.NewSlot[alaya.EmbeddingStatus](p)
	log := &logger{}
	ps := p.Mount(&Piece{Slots: Slots{Memory: mem}, Slot: out, Home: t.TempDir(), Model: "m", Log: log.log})
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "embeddings") })
	sys1, _ := alaya.OpenInMemory(eventbus.New())
	t.Cleanup(func() { _ = sys1.Close() })
	d1, _ := mem.Provide(p.Root(), sys1)
	waitState(t, ps, compose.Active)

	d1()
	waitState(t, ps, compose.Sleeping)
	if _, _, ok := out.Get(); ok {
		t.Fatal("status outlived its memory provider")
	}
	sys2, _ := alaya.OpenInMemory(eventbus.New())
	t.Cleanup(func() { _ = sys2.Close() })
	d2, _ := mem.Provide(p.Root(), sys2)
	defer d2()
	waitState(t, ps, compose.Active)
}

// TestNoSlotFailsBeforeAnything: misconfiguration is a failure; an
// unprovisioned machine is not.
func TestNoSlotFailsBeforeAnything(t *testing.T) {
	p := compose.New()
	mem := compose.NewSlot[*alaya.System](p)
	log := &logger{}
	ps := p.Mount(&Piece{Slots: Slots{Memory: mem}, Home: t.TempDir(), Model: "m", Log: log.log}) // Slot nil
	t.Cleanup(func() { _ = p.Unmount(context.Background(), "embeddings") })
	sys, _ := alaya.OpenInMemory(eventbus.New())
	t.Cleanup(func() { _ = sys.Close() })
	d, _ := mem.Provide(p.Root(), sys)
	defer d()
	waitState(t, ps, compose.Failed)
}
