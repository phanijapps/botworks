package boot

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// TestARestartClosesDelegationRecords (40b): a child the orphan sweep
// closed as interrupted gets its `delegation_completed` once — durable,
// nested under its start, published — and never a second time.
func TestARestartClosesDelegationRecords(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store.SetDaemonID(store.DaemonID("life-1"))
	t.Cleanup(func() { store.SetDaemonID("") })
	root, err := db.EnsureSession("s1", "research")
	if err != nil {
		t.Fatal(err)
	}
	child, err := db.StartChildExecution("s1", root, "reviewer", "left mid-flight")
	if err != nil {
		t.Fatal(err)
	}
	started := store.Event{ID: "evt-started", SessionID: "s1", ExecutionID: root, Kind: string(domain.EventDelegationStarted),
		Payload: `{"delegation":{"execution_id":"` + child + `","child_agent":"reviewer","task":"left mid-flight"}}`}
	if err := db.AppendEvent(started); err != nil {
		t.Fatal(err)
	}
	store.SetDaemonID(store.DaemonID("life-2")) // the restart
	if _, err := db.SweepOrphans("interrupted: the daemon restarted while this run was in flight"); err != nil {
		t.Fatal(err)
	}
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	live := make(chan domain.TimelineEvent, 16)
	sub := bus.Subscribe(context.Background(), "s1")
	go func() {
		for evt := range sub.Events() {
			live <- evt
		}
	}()
	if err := closeDelegationRecords(context.Background(), db, bus); err != nil {
		t.Fatal(err)
	}
	events, err := db.Events("s1", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	var completions []store.Event
	for _, ev := range events {
		if ev.Kind == string(domain.EventDelegationCompleted) {
			completions = append(completions, ev)
		}
	}
	if len(completions) != 1 {
		t.Fatalf("completion frames: %d", len(completions))
	}
	c := completions[0]
	var payload struct {
		Delegation domain.DelegationPayload `json:"delegation"`
	}
	if err := json.Unmarshal([]byte(c.Payload), &payload); err != nil || payload.Delegation.ExecutionID != child || payload.Delegation.Status != "interrupted" || payload.Delegation.ChildAgent != "reviewer" {
		t.Fatalf("the completion: %s (%v)", c.Payload, err)
	}
	if c.ParentID != "evt-started" || c.ExecutionID != root { // nested under the start, on the parent's execution
		t.Fatalf("parent %q execution %q", c.ParentID, c.ExecutionID)
	}
	if !strings.Contains(c.Payload, `"agent":"root"`) {
		t.Fatalf("the durable payload names the parent's agent: %s", c.Payload)
	}
	select {
	case evt := <-live:
		if evt.Kind != domain.EventDelegationCompleted || evt.Delegation == nil || evt.Delegation.ExecutionID != child || evt.Agent != "root" {
			t.Fatalf("the published frame: %+v", evt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the completion was not published")
	}
	// once: the record is closed, a second pass finds nothing and publishes nothing
	if err := closeDelegationRecords(context.Background(), db, bus); err != nil {
		t.Fatal(err)
	}
	if events, _ = db.Events("s1", "", 100); len(events) != 2 {
		t.Fatalf("a second completion was written: %d events", len(events))
	}
	select {
	case evt := <-live:
		t.Fatalf("a second frame was published: %+v", evt)
	case <-time.After(300 * time.Millisecond):
	}
}
