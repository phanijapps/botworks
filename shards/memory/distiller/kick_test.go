package distiller

import (
	"context"
	"testing"
	"time"

	"zbot/zh/domain"
)

// A4: a nudge fires a pass now, at most once a minute; the summary of the
// last cycle is readable.
func TestKickWakesTheWorkerWithinTheFloor(t *testing.T) {
	llm := &fakeLLM{response: sampleExtraction()}
	sess := Session{ID: "s-kick", ExecutionID: "e", Finished: true, Messages: []SessionMessage{{Role: "user", Content: "I use pnpm."}}}
	d, sys, _ := newDistillerForTest(t, llm, []Session{sess})
	d.interval = time.Hour // the tick will not fire; only a kick can
	if _, ok := d.LastPass(); ok {
		t.Fatal("no pass has run yet")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	if !d.Kick() {
		t.Fatal("the first nudge wakes the worker")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		page, _ := sys.History(ctx, domain.HistoryRequest{Limit: 20})
		if len(page.Items) == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the kicked pass did not distil the session")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if d.Kick() {
		t.Fatal("a second nudge within the floor is absorbed")
	}
	sum, ok := d.LastPass()
	if !ok || sum.Distilled != 1 || sum.Failed != 0 {
		t.Fatalf("the last pass's summary: %+v (%v)", sum, ok)
	}
}

// A5: the source is asked for sessions the terminal markers do not rule
// out, so an unprocessed session older than the window is still reached;
// the pass counts the dead letters it skipped.
func TestSourceSkipsTerminalSessionsAndCountsDead(t *testing.T) {
	llm := &fakeLLM{response: sampleExtraction()}
	msgs := []SessionMessage{{Role: "user", Content: "I use pnpm."}}
	src := &fakeSource{sessions: []Session{
		{ID: "dead", ExecutionID: "e", Finished: true, Messages: msgs},
		{ID: "done", ExecutionID: "e", Finished: true, Messages: msgs},
		{ID: "old", ExecutionID: "e", Finished: true, Messages: msgs},
	}}
	d, sys, _ := newDistillerForTest(t, llm, nil)
	d.source = src
	ctx := context.Background()
	_ = sys.MarkDistillationFailure(ctx, "dead", 3, true, "parse: $: not json", "")
	_ = sys.MarkDistilled(ctx, "done", 0, false)
	d.Pass(ctx)
	page, _ := sys.History(ctx, domain.HistoryRequest{Limit: 20})
	if len(page.Items) != 3 {
		t.Fatalf("the unprocessed session is distilled through: %d records", len(page.Items))
	}
	if len(src.skipped) != 2 || src.skipped[0] != "dead" || src.skipped[1] != "done" {
		t.Fatalf("the source skipped exactly the terminal sessions: %v", src.skipped)
	}
	if sum, _ := d.LastPass(); sum.Distilled != 1 || sum.Dead != 1 {
		t.Fatalf("the summary counts the one dead letter it skipped: %+v", sum)
	}
}
