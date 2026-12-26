package store

import (
	"strings"
	"testing"
)

// TestSweepOrphansClosesOnlyPreviousLifetimes is the regression for the
// 2026-12-01 orphan: a run killed by a daemon restart stayed 'running'
// forever, so the UI showed a dead run as live. A new lifetime must close
// rows from previous lifetimes (and legacy unstamped rows) while leaving
// its own live runs untouched.
func TestSweepOrphansClosesOnlyPreviousLifetimes(t *testing.T) {
	s := openMem(t)

	// Lifetime A: a root that will be orphaned by the "restart".
	SetDaemonID("life-a")
	rootA, err := s.EnsureSession("sess-a", "research")
	if err != nil {
		t.Fatal(err)
	}
	// A legacy row with no stamp at all (predates the column).
	if _, err := s.DB().Exec(`INSERT INTO executions (id, session_id, agent, status, delegation, created_at) VALUES ('exec-legacy', 'sess-a', 'root', 'running', 'root', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	// A finished row from lifetime A must stay finished (not re-touched).
	if _, err := s.DB().Exec(`UPDATE executions SET status='completed', finished_at='x' WHERE id=?`, rootA); err != nil {
		t.Fatal(err)
	}
	// Reopen rootA so it is "running" when lifetime A dies.
	if _, err := s.EnsureSession("sess-a", "research"); err != nil {
		t.Fatal(err)
	}

	// Lifetime B boots: stamp, then sweep.
	SetDaemonID("life-b")
	n, err := s.SweepOrphans("daemon restarted")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 { // rootA + legacy; the completed row was already closed before reopen, so it's running again → counted
		t.Fatalf("want 2 orphans closed, got %d", n)
	}
	for _, id := range []string{rootA, "exec-legacy"} {
		st, errText := readStatusAndError(t, s, id)
		if st != "interrupted" {
			t.Fatalf("%s: want interrupted, got %s", id, st)
		}
		if !strings.Contains(errText, "daemon restarted") {
			t.Fatalf("%s: reason missing: %q", id, errText)
		}
	}

	// Lifetime B starts its own run: the sweep must NOT close it.
	rootB, err := s.EnsureSession("sess-b", "research")
	if err != nil {
		t.Fatal(err)
	}
	n, err = s.SweepOrphans("daemon restarted")
	if err != nil || n != 0 {
		t.Fatalf("second sweep must find nothing (own live run): %d %v", n, err)
	}
	if st, _ := readStatusAndError(t, s, rootB); st != "running" {
		t.Fatal("own live run must stay running")
	}
}

// TestSweepOrphansPreservesExistingError: an orphan that already carries an
// error keeps it (the sweep only fills a blank).
func TestSweepOrphansPreservesExistingError(t *testing.T) {
	s := openMem(t)
	SetDaemonID("life-a")
	root, _ := s.EnsureSession("sess-e", "research")
	if _, err := s.DB().Exec(`UPDATE executions SET error='provider said no' WHERE id=?`, root); err != nil {
		t.Fatal(err)
	}
	SetDaemonID("life-b")
	if _, err := s.SweepOrphans("restarted"); err != nil {
		t.Fatal(err)
	}
	if _, got := readStatusAndError(t, s, root); !strings.Contains(got, "provider said no") {
		t.Fatalf("existing error must be preserved, got %q", got)
	}
}

// TestSweepOrphansNoStampIsNoOp: without a lifetime stamp nothing is swept
// (tests and tools that never call SetDaemonID).
func TestSweepOrphansNoStampIsNoOp(t *testing.T) {
	s := openMem(t)
	daemonID = ""
	root, _ := s.EnsureSession("sess-n", "research")
	n, err := s.SweepOrphans("x")
	if err != nil || n != 0 {
		t.Fatalf("no stamp → no sweep: %d %v", n, err)
	}
	if st, _ := readStatusAndError(t, s, root); st != "running" {
		t.Fatal("run must stay running without a stamp")
	}
}

func readStatusAndError(t *testing.T, s *Store, id string) (string, string) {
	t.Helper()
	var st string
	var execErr *string
	if err := s.DB().QueryRow(`SELECT status, error FROM executions WHERE id=?`, id).Scan(&st, &execErr); err != nil {
		t.Fatal(err)
	}
	if execErr == nil {
		return st, ""
	}
	return st, *execErr
}

// AbandonExecution closes ONLY a still-running row; a finished one (the
// engine's own terminal write) is left exactly as it is — the guard that
// makes "close what you opened" safe to call after a real finish.
func TestAbandonExecutionClosesOnlyRunningRows(t *testing.T) {
	t.Parallel()
	s := openMem(t)
	running, _ := s.EnsureSession("abandon-running", "research")
	finished, _ := s.EnsureSession("abandon-finished", "research")
	if err := s.FinishExecution(finished, "completed", "", 10, 5); err != nil {
		t.Fatal(err)
	}
	if err := s.AbandonExecution(running, "interrupted: test"); err != nil {
		t.Fatal(err)
	}
	status, _, _ := s.ExecutionResult(running)
	if status != "interrupted" {
		t.Fatalf("running row not closed: %q", status)
	}
	// The finished row is untouched — status AND tokens.
	status, _, _ = s.ExecutionResult(finished)
	if status != "completed" {
		t.Fatalf("finished row was modified: %q", status)
	}
	var ti, to int64
	if err := s.db.QueryRow(`SELECT tokens_in, tokens_out FROM executions WHERE id = ?`, finished).Scan(&ti, &to); err != nil || ti != 10 || to != 5 {
		t.Fatalf("finished row's tokens changed: in=%d out=%d err=%v", ti, to, err)
	}
	// Idempotent: abandoning an already-closed row is a no-op, not an error.
	if err := s.AbandonExecution(finished, "again"); err != nil {
		t.Fatalf("second abandon: %v", err)
	}
	if status, _, _ = s.ExecutionResult(finished); status != "completed" {
		t.Fatalf("idempotent abandon changed status: %q", status)
	}
}

// ReconcileGhostRuns closes THIS lifetime's running root rows when nothing
// is in flight (no live engine run, no running intent, past the grace
// window); it never touches a live run, a pre-engine run (intent still
// running), a just-opened row, or a previous lifetime's (the boot sweep
// owns those). The pre-engine and grace cases are the race caught live on
// 2026-12-01: a root is opened by the sender BEFORE intent analysis, and
// the engine registers the run only after it.
func TestReconcileGhostRunsClosesOnlyGhostsOfThisLifetime(t *testing.T) {
	// NOT parallel: daemonID is a package global shared with the sweep tests.
	s := openMem(t)
	SetDaemonID("daemon-reconcile")
	t.Cleanup(func() { SetDaemonID("") })
	ghost, _ := s.EnsureSession("ghost", "research")
	live, _ := s.EnsureSession("live", "research")
	preEngine, _ := s.EnsureSession("pre-engine", "research")
	young, _ := s.EnsureSession("young", "research")
	chat, _ := s.EnsureSession("busy-chat", "chat")
	// Age the rows that should be eligible; leave 'young' as-is (just opened).
	if _, err := s.db.Exec(`UPDATE executions SET created_at = strftime('%Y-%m-%dT%H:%M:%fZ','now','-60 seconds')
		WHERE id IN (?, ?, ?, ?)`, ghost, live, preEngine, chat); err != nil {
		t.Fatal(err)
	}
	// The pre-engine phase: intent analysis running, RunGoal not yet called.
	if _, err := s.db.Exec(`INSERT INTO executions (id, session_id, status, delegation, created_at, daemon_id)
		VALUES (?, 'pre-engine', 'running', 'intent', strftime('%Y-%m-%dT%H:%M:%fZ','now','-1 second'), 'daemon-reconcile')`, "exec-intent-"+preEngine); err != nil {
		t.Fatal(err)
	}
	// A previous lifetime's row: stamped with another daemon id.
	if _, err := s.EnsureSession("old", "research"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE executions SET daemon_id = 'daemon-previous' WHERE id = 'exec-root-old'`); err != nil {
		t.Fatal(err)
	}
	closed, err := s.ReconcileGhostRuns(func(sid string) bool { return sid == "live" }, "interrupted: test")
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 1 || closed[0] != "ghost" {
		t.Fatalf("expected only the ghost closed, got %v", closed)
	}
	if st, _, _ := s.ExecutionResult(ghost); st != "interrupted" {
		t.Fatalf("ghost not closed: %q", st)
	}
	if st, _, _ := s.ExecutionResult(live); st != "running" {
		t.Fatalf("LIVE run was closed by the reconcile: %q", st)
	}
	if st, _, _ := s.ExecutionResult(preEngine); st != "running" {
		t.Fatalf("PRE-ENGINE run (intent still running) was closed by the reconcile: %q", st)
	}
	if st, _, _ := s.ExecutionResult(young); st != "running" {
		t.Fatalf("JUST-OPENED row (inside the grace window) was closed: %q", st)
	}
	if st, _, _ := s.ExecutionResult(chat); st != "running" {
		t.Fatalf("quick chat was closed by research reconciliation: %q", st)
	}
	// Once the intent finishes without the engine going live, the same
	// row IS a ghost and the next reconcile closes it.
	if err := s.FinishExecution("exec-intent-"+preEngine, "completed", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE executions SET created_at = strftime('%Y-%m-%dT%H:%M:%fZ','now','-60 seconds') WHERE id = ?`, preEngine); err != nil {
		t.Fatal(err)
	}
	if closed, err := s.ReconcileGhostRuns(func(string) bool { return false }, "interrupted: test"); err != nil || len(closed) != 2 {
		t.Fatalf("after the intent finished, pre-engine and young should be ghosts: %v %v", closed, err)
	}
	if st, _, _ := s.ExecutionResult(preEngine); st != "interrupted" {
		t.Fatalf("pre-engine row not closed after its intent finished: %q", st)
	}
	var st string
	if err := s.db.QueryRow(`SELECT status FROM executions WHERE id = 'exec-root-old'`).Scan(&st); err != nil || st != "running" {
		t.Fatalf("previous lifetime's row must be left for the boot sweep: %q %v", st, err)
	}
	// No predicate (nil) is an explicit no-op.
	if c, err := s.ReconcileGhostRuns(nil, "x"); err != nil || c != nil {
		t.Fatalf("nil predicate must be a no-op: %v %v", c, err)
	}
}
