package registry

import (
	"testing"
	"time"
)

func TestSnapshotLeaseBlocksRegistryMutationUntilDispatchFinishes(t *testing.T) {
	r := New()
	entered := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	go func() { _ = r.WithSnapshot(func(Snapshot) error { close(entered); <-release; return nil }) }()
	<-entered
	go func() { r.reloadMu.Lock(); r.snap.Store(emptySnapshot()); r.reloadMu.Unlock(); close(finished) }()
	select {
	case <-finished:
		t.Fatal("mutation crossed snapshot lease")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("mutation remained blocked after lease")
	}
}
