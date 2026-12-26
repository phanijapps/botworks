package eino

import (
	"sync"
	"testing"
)

func TestPendingToolOccurrencesMatchArgumentsConcurrently(t *testing.T) {
	state := newRunState(0)
	state.pendingIDs = map[string][]string{"ghost\x00{\"x\":1}": {"one"}, "ghost\x00{\"x\":2}": {"two"}}
	var wg sync.WaitGroup
	type result struct{ args, id string }
	got := make(chan result, 2)
	for _, args := range []string{`{"x":1}`, `{"x":2}`} {
		wg.Go(func() { got <- result{args, state.pendingID("ghost", args)} })
	}
	wg.Wait()
	close(got)
	seen := map[string]string{}
	for item := range got {
		seen[item.args] = item.id
	}
	if seen[`{"x":1}`] != "one" || seen[`{"x":2}`] != "two" {
		t.Fatalf("occurrences lost or mismatched: %v", seen)
	}
}
