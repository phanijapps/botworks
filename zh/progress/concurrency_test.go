package progress

import (
	"sync"
	"testing"
)

func TestConcurrentToolResults(t *testing.T) {
	tracker := New()
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() { tracker.Record("search", "{}", "") })
	}
	wg.Wait()
	if tracker.Iterations() != 50 {
		t.Fatalf("lost tool results: %d", tracker.Iterations())
	}
}
