package store

import (
	"strings"
	"testing"
)

// TestChildExecutionIsTiedToItsParent (40): a child is a separate
// execution in the parent's session — refused for a parent outside the
// session — stamped with this lifetime, carrying its task; its answer is
// its last tool-free row.
func TestChildExecutionIsTiedToItsParent(t *testing.T) {
	s, err := Open(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	SetDaemonID(DaemonID("lifetime-1"))
	t.Cleanup(func() { SetDaemonID("") })
	root, err := s.EnsureSession("s1", "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnsureSession("s0", "research"); err != nil { // a root that exists — in ANOTHER session
		t.Fatal(err)
	}
	if err := s.FinishExecution("exec-root-s0", "completed", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartChildExecution("s1", "exec-root-elsewhere", "reviewer", "task"); err == nil || !strings.Contains(err.Error(), "not a running execution of session") {
		t.Fatalf("a parent outside the session started a child: %v", err)
	}
	if id, err := s.StartChildExecution("s1", "exec-root-s0", "reviewer", "task"); err == nil {
		t.Fatalf("another session's root started a child here: %s", id)
	}
	if id, err := s.StartChildExecution("s0", "exec-root-s0", "reviewer", "task"); err == nil {
		t.Fatalf("an ended parent started a child: %s", id)
	}
	id, err := s.StartChildExecution("s1", root, "reviewer", "review the plan")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id, "exec-child-reviewer-") {
		t.Fatalf("id = %q", id)
	}
	kids, err := s.ChildExecutions("s1", root)
	if err != nil || len(kids) != 1 {
		t.Fatalf("children = %v, %v", kids, err)
	}
	if kids[0].ID != id || kids[0].Agent != "reviewer" || kids[0].Task != "review the plan" || kids[0].Status != "running" {
		t.Fatalf("child row: %+v", kids[0])
	}
	var stamped bool
	if err := s.db.QueryRow(`SELECT daemon_id IS NOT NULL FROM executions WHERE id = ?`, id).Scan(&stamped); err != nil || !stamped {
		t.Fatalf("the child is not stamped with this lifetime: %v", err)
	}
	for _, m := range []Message{
		{ID: "m1", SessionID: "s1", ExecutionID: id, Role: "user", Content: "review the plan"},
		{ID: "m2", SessionID: "s1", ExecutionID: id, Role: "assistant", ToolCalls: `[{"id":"c1","type":"function","function":{"name":"bash","arguments":"{}"}}]`},
		{ID: "m3", SessionID: "s1", ExecutionID: id, Role: "assistant", Content: "three flaws"},
	} {
		if _, err := s.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	if a, err := s.ChildAnswer("s1", id); err != nil || a != "three flaws" {
		t.Fatalf("answer = %q, %v", a, err)
	}
	if err := s.FinishExecution(id, "completed", "", 120, 80); err != nil {
		t.Fatal(err)
	}
	// a restart: a child left running by the previous lifetime is closed as interrupted, never rerun
	orphan, err := s.StartChildExecution("s1", root, "reviewer", "left running")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishExecution(root, "completed", "", 0, 0); err != nil { // the root itself ended cleanly
		t.Fatal(err)
	}
	SetDaemonID(DaemonID("lifetime-2"))
	if _, err := s.EnsureSession("s2", "research"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartChildExecution("s2", "exec-root-s2", "reviewer", "left running"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.SweepOrphans("daemon restarted"); err != nil || n != 1 {
		t.Fatalf("swept %d, %v", n, err)
	}
	kids, _ = s.ChildExecutions("s2", "exec-root-s2")
	if len(kids) != 1 || kids[0].Status != "running" {
		t.Fatalf("this lifetime's child was swept: %+v", kids)
	}
	var status string
	if err := s.db.QueryRow(`SELECT status FROM executions WHERE id = ?`, orphan).Scan(&status); err != nil || status != "interrupted" {
		t.Fatalf("the previous lifetime's child: %q, %v", status, err)
	}
}

// InterruptedDelegations (40b) lists the children a restart closed whose
// record has no completion — once: a completion naming the child takes it
// off the list; a running child and a root are never on it.
func TestInterruptedDelegationsListTheOnesWithoutARecord(t *testing.T) {
	s, err := Open(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	SetDaemonID(DaemonID("life-1"))
	t.Cleanup(func() { SetDaemonID("") })
	root, err := s.EnsureSession("s1", "research")
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := s.StartChildExecution("s1", root, "reviewer", "left mid-flight")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(Event{ID: "evt-started", SessionID: "s1", ExecutionID: root, Kind: "delegation_started", Payload: `{"delegation":{"execution_id":"` + orphan + `"}}`}); err != nil {
		t.Fatal(err)
	}
	// a sibling whose task QUOTES the first one's id, and the retired analyst's row: neither is the first one's record
	if _, err := s.StartChildExecution("s1", root, "reviewer", "check "+orphan+" again"); err != nil {
		t.Fatal(err)
	}
	analyst := insertLegacyAnalysisExecution(t, s, "s1", "an old analysis")
	for _, legacy := range []Event{
		{ID: "evt-legacy", SessionID: "s1", ExecutionID: analyst, Kind: "delegation_started", Payload: "not json"},
		{ID: "evt-legacy-done", SessionID: "s1", ExecutionID: analyst, Kind: "delegation_completed", Payload: "not json"},
	} { // a payload that is not JSON (a legacy row), on either lookup, must not break it
		if err := s.AppendEvent(legacy); err != nil {
			t.Fatal(err)
		}
	}
	SetDaemonID(DaemonID("life-2"))
	if n, err := s.SweepOrphans("daemon restarted"); err != nil || n != 4 { // the root, both children and the analyst row
		t.Fatalf("swept %d, %v", n, err)
	}
	if _, err := s.EnsureSession("s1", "research"); err != nil { // the root reopens under this lifetime (a continuation)
		t.Fatal(err)
	}
	running, err := s.StartChildExecution("s1", root, "reviewer", "still going") // this lifetime's: never on the list
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.InterruptedDelegations()
	if err != nil || len(got) != 2 { // the two the sweep closed, oldest first; the analyst's row is no delegation
		t.Fatalf("interrupted delegations: %+v %v", got, err)
	}
	if got[1].Task != "check "+orphan+" again" || got[1].StartedEventID != "" {
		t.Fatalf("the sibling's record: %+v", got[1])
	}
	if err := s.SetExecutionAgent(root, "coordinator"); err != nil { // a named root agent is what the record names
		t.Fatal(err)
	}
	if named, err := s.InterruptedDelegations(); err != nil || len(named) != 2 || named[0].ParentAgent != "coordinator" || named[1].ParentAgent != "coordinator" {
		t.Fatalf("a named root's agent on the record: %+v %v", named, err)
	}
	if got[0].ChildID != orphan || got[0].ParentID != root || got[0].Agent != "reviewer" || got[0].Task != "left mid-flight" || got[0].StartedEventID != "evt-started" || got[0].SessionID != "s1" || got[0].ParentAgent != "root" {
		t.Fatalf("the record: %+v", got[0])
	}
	// the sibling completed; its payload quotes the first one's id in its task — the first one is still open (an exact field match, never a substring)
	kids, _ := s.ChildExecutions("s1", root)
	for _, k := range kids {
		if k.ID == orphan || k.Task != "check "+orphan+" again" {
			continue
		}
		if err := s.AppendEvent(Event{ID: "evt-sibling-done", SessionID: "s1", ExecutionID: root, Kind: "delegation_completed",
			Payload: `{"delegation":{"execution_id":"` + k.ID + `","task":"` + k.Task + `","status":"interrupted"}}`}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err = s.InterruptedDelegations(); err != nil || len(got) != 1 || got[0].ChildID != orphan {
		t.Fatalf("after the sibling's completion: %+v %v", got, err)
	}
	if err := s.AppendEvent(Event{ID: "evt-done", SessionID: "s1", ExecutionID: root, Kind: "delegation_completed", Payload: `{"delegation":{"execution_id":"` + orphan + `","status":"interrupted"}}`}); err != nil {
		t.Fatal(err)
	}
	if got, err = s.InterruptedDelegations(); err != nil || len(got) != 0 {
		t.Fatalf("after the completion: %+v %v", got, err)
	}
	if c, ok, _ := s.ChildExecution("s1", running); !ok || c.Status != "running" {
		t.Fatalf("this lifetime's child: %+v %v", c, ok)
	}
	// another session's child, the root, and the analyst's row are no delegated child of this session
	if _, err := s.EnsureSession("s2", "research"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{running, root, analyst} {
		if id == running {
			if _, ok, _ := s.ChildExecution("s2", id); ok {
				t.Fatal("another session read this session's child")
			}
			continue
		}
		if _, ok, _ := s.ChildExecution("s1", id); ok {
			t.Fatalf("%s read as a delegated child", id)
		}
	}
}
