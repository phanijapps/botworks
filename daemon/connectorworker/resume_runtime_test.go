//go:build unix

package connectorworker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	operator "zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

func TestManagedEchoResumeAcrossLifetimes(t *testing.T) {
	if !automaticResumeSupported() {
		t.Skip("automatic managed recovery is Linux-qualified")
	}
	home := t.TempDir()
	archive, err := os.ReadFile(filepath.Join("..", "..", "scripts", "connectors", "echo.zip"))
	if err != nil {
		t.Fatal(err)
	}
	var agentID = "lead-id"
	policy := testTargetPolicy()
	policy.ResolveResume = func(_ context.Context, ref string) (string, string, bool) { return agentID, "ward-id", ref == "lead" }
	start := func() (*Lifecycle, func()) {
		ledger, err := OpenLedger(t.Context(), home)
		if err != nil {
			t.Fatal(err)
		}
		router, m, stop := StartLifecycle(t.Context(), home, "", EventIntake(ledger, policy), Dispatch{}, nil)
		server := httptest.NewServer(router)
		if err := m.ConfigureManagedWorkers(t.Context(), server.URL); err != nil {
			t.Fatal(err)
		}
		return m, func() { m.StopManagedWorkers(); server.Close(); stop(); _ = ledger.Close() }
	}
	m, stop := start()
	review, err := m.ReviewArchive(t.Context(), archive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.InstallApprovedPackage(t.Context(), review.ReviewId, review.Commit, &operator.ConnectorActivation{Agent: "lead", Scope: "local", AutomaticStart: new(true)}); err != nil {
		t.Fatal(err)
	}
	waitState := func(m *Lifecycle, desired bool, state string) operator.ConnectorInventoryConnection {
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			view, err := m.Inventory(t.Context())
			if err == nil && len(view.Apps) > 0 && len(view.Apps[0].Connections) > 0 {
				account := view.Apps[0].Connections[0]
				if account.Resume != nil && account.Resume.DesiredEnabled == desired && string(account.Resume.State) == state {
					return account
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		view, err := m.Inventory(t.Context())
		t.Fatalf("wanted desired=%v state=%s: %+v %v", desired, state, view, err)
		return operator.ConnectorInventoryConnection{}
	}
	invoke := func(m *Lifecycle, invocation string) {
		result, err := m.InvokeAction(t.Context(), domain.ConnectorActionCall{Execution: "resume-proof", Invocation: invocation, Agent: "lead", RootAgent: "lead", Request: json.RawMessage(`{"connection":"echo","scope":"local","operation":{"name":"echo.text","version":1},"input":{"text":"Hello Karta"}}`)})
		if err != nil || string(result) != `{"text":"Hello Karta"}` {
			t.Fatalf("Echo: %s %v", result, err)
		}
	}
	waitState(m, true, "ready")
	invoke(m, "before-restart")
	original, err := readSnapshot(home)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	m, stop = start()
	waitState(m, true, "ready")
	invoke(m, "after-restart")
	current, err := readSnapshot(home)
	if err != nil || current.Connections["echo"].Generation <= original.Connections["echo"].Generation {
		t.Fatalf("generation did not advance: %v", err)
	}
	for key := range original.Credentials {
		if _, ok := current.Credentials[key]; ok {
			t.Fatal("old credential recovered")
		}
	}
	// Unexpected exit must rotate authority and recover under the same intent.
	m.worker.mu.Lock()
	child := m.managed.processes["echo"]
	child.cancel()
	m.worker.mu.Unlock()
	<-child.done
	waitState(m, true, "ready")
	invoke(m, "after-crash")
	// Pause preserves desire; resume returns only the approved connection.
	for _, action := range []operator.ConnectorLifecycleAction{operator.Disable, operator.Enable} {
		input := operator.ConnectorLifecycleInput{Action: action, Scope: operator.App, TargetId: "echo"}
		preview, err := m.Preview(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Apply(t.Context(), "app-"+string(action), operator.ConnectorLifecycleApply{Input: input, Revision: preview.Revision}); err != nil {
			t.Fatal(err)
		}
		if action == operator.Disable {
			waitState(m, true, "paused")
		} else {
			waitState(m, true, "ready")
		}
	}
	// Turning automatic start off while ready keeps the current worker alive
	// but stops subsequent boots. A stale revision cannot change the policy.
	account := waitState(m, true, "ready")
	revision := account.Resume.Revision
	if err := m.SetStartupPolicy(t.Context(), "echo", operator.ConnectorStartupPolicy{Revision: revision, AutomaticStart: false}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetStartupPolicy(t.Context(), "echo", operator.ConnectorStartupPolicy{Revision: revision, AutomaticStart: true}); !errors.Is(err, ErrLifecycleStale) {
		t.Fatalf("stale policy: %v", err)
	}
	invoke(m, "manual-current")
	stop()
	m, stop = start()
	account = waitState(m, true, "stopped")
	if account.Enabled {
		t.Fatal("manual preference restarted")
	}
	if err := m.RetryStartup(t.Context(), "echo", account.Resume.Revision); err != nil {
		t.Fatal(err)
	}
	account = waitState(m, true, "ready")
	if err := m.SetStartupPolicy(t.Context(), "echo", operator.ConnectorStartupPolicy{Revision: account.Resume.Revision, AutomaticStart: true}); err != nil {
		t.Fatal(err)
	}
	// Disable is durable and a mobile one-shot can never widen that preference.
	input := operator.ConnectorLifecycleInput{Action: operator.Disable, Scope: operator.Connection, TargetId: "echo"}
	preview, err := m.Preview(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(t.Context(), "disable-resume", operator.ConnectorLifecycleApply{Input: input, Revision: preview.Revision}); err != nil {
		t.Fatal(err)
	}
	waitState(m, false, "stopped")
	stop()
	m, stop = start()
	waitState(m, false, "stopped")
	if err := m.ActivateMobile(t.Context(), "echo", operator.ConnectorActivation{Agent: "lead", Scope: "local", AutomaticStart: new(true)}); !errors.Is(err, ErrLifecycleInvalid) {
		t.Fatalf("mobile persisted approval: %v", err)
	}
	if err := m.ActivateMobile(t.Context(), "echo", operator.ConnectorActivation{Agent: "lead", Scope: "local"}); err != nil {
		t.Fatal(err)
	}
	waitState(m, false, "temporary")
	stop()
	m, stop = start()
	waitState(m, false, "stopped")
	// Explicit enable approves a new generation. A replacement agent identity
	// cannot inherit automatic startup approval after another restart.
	if err := m.Activate(t.Context(), "echo", operator.ConnectorActivation{Agent: "lead", Scope: "local", AutomaticStart: new(true)}); err != nil {
		t.Fatal(err)
	}
	stop()
	agentID = "replacement-agent-id"
	m, stop = start()
	defer stop()
	account = waitState(m, true, "attention_required")
	if account.Enabled {
		t.Fatal("replacement agent inherited execution approval")
	}
}

func TestResumeRetryBudget(t *testing.T) {
	intent := resumeIntent{Desired: true, Automatic: true}
	for i := 0; i < 3; i++ {
		intent = failedResume(intent, 1000, "worker_start_failed")
		if intent.State != "retry_wait" || intent.NextAttempt <= 1000 {
			t.Fatalf("retry %d: %+v", i, intent)
		}
		intent.Attempts++
	}
	intent = failedResume(intent, 1000, "worker_start_failed")
	if intent.State != "attention_required" || intent.NextAttempt != 0 {
		t.Fatal("retry budget did not latch")
	}
}

func TestResumeRejectsCorruptRetryState(t *testing.T) {
	home := t.TempDir()
	ledger := eventTestLedger(t, home)
	intent := resumeIntent{ID: "echo", App: "echo", Launch: "echo", Revision: "one", Agent: "lead", AgentID: "a", WardID: "w", Scope: "local", PackageRevision: "bad", Tree: "bad", State: "retry_wait", Attempts: -1, Desired: true, Automatic: true}
	raw, err := json.Marshal(intent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.db.Exec("INSERT INTO connector_resume_intents(connection_id,body) VALUES (?,?)", "echo", raw); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.resumeIntents(t.Context()); !errors.Is(err, errRegistration) {
		t.Fatalf("corrupt state: %v", err)
	}
	if err := ledger.resetResumeApprovals(t.Context()); err != nil {
		t.Fatal(err)
	}
	if intents, err := ledger.resumeIntents(t.Context()); err != nil || len(intents) != 0 {
		t.Fatalf("recovery: %+v %v", intents, err)
	}
}
