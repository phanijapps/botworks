//go:build unix

package connectorworker

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	operator "zbot/daemon/server/apigen"
	api "zbot/daemon/server/apigen/worker"
)

func fixtureLifecycle(f *syntheticReplyFixture) *Lifecycle {
	return &Lifecycle{worker: f.svc, ledger: f.ledger}
}

func lifecycleInput(action operator.ConnectorLifecycleAction, scope operator.ConnectorLifecycleScope, id string) operator.ConnectorLifecycleInput {
	return operator.ConnectorLifecycleInput{Action: action, Scope: scope, TargetId: id}
}

func previewApply(t *testing.T, m *Lifecycle, input operator.ConnectorLifecycleInput) operator.ConnectorLifecycleApply {
	t.Helper()
	preview, err := m.Preview(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	return operator.ConnectorLifecycleApply{Input: input, Revision: preview.Revision}
}

func applyLifecycleFixture(t *testing.T, m *Lifecycle, id string, input operator.ConnectorLifecycleInput) operator.ConnectorLifecycleOperation {
	t.Helper()
	op, err := m.Apply(t.Context(), id, previewApply(t, m, input))
	if err != nil {
		t.Fatal(err)
	}
	return op
}

func beginLifecycleReply(t *testing.T, f *syntheticReplyFixture, id string) (string, api.ConnectorWorkerClaimedJob) {
	t.Helper()
	f.complete(t, id)
	job := f.materialize(t, id)
	claim := f.claim(t, f.worker, id, executeMode)
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+job+"/begin", f.worker, leaseInput(claim.Lease, "")), 200)
	return job, claim
}

func TestConnectorLifecycleDrainSurvivesRestartAndIsResultOnly(t *testing.T) {
	f := syntheticReplies(t)
	job, claim := beginLifecycleReply(t, f, "begun")
	f.complete(t, "next")
	unbegun := f.materialize(t, "next")
	lease := f.claim(t, f.sibling, "not-begun", executeMode)
	m := fixtureLifecycle(f)
	request := previewApply(t, m, lifecycleInput(operator.Disconnect, operator.Connection, "acct-a"))
	op, err := m.Apply(t.Context(), "disconnect-a", request)
	if err != nil {
		t.Fatal(err)
	}
	if op.Affected[0].BegunJobs != 1 || op.Affected[0].PendingJobs != 0 || op.Affected[0].DrainUntil == nil {
		t.Fatalf("expected one draining job and no unbegun work: %+v", op.Affected)
	}
	f.reopen(t)
	m = fixtureLifecycle(f)
	replay, err := m.Apply(t.Context(), "disconnect-a", request)
	if err != nil || replay.AppliedAt != op.AppliedAt {
		t.Fatalf("operation was not recovered: %+v %v", replay, err)
	}
	expectProblem(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""), 401, api.Unauthenticated)
	statusIs(t, workerRequest(f.router(), "GET", selfPath, f.other, ""), 200)
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+unbegun+"/begin", f.sibling, leaseInput(lease.Lease, "")), 401, api.Unauthenticated)
	wrong := leaseInput(lease.Lease, `,"outcome":"succeeded"`)
	expectProblem(t, workerRequest(f.router(), "PUT", jobsPath+unbegun+"/result", f.sibling, wrong), 409, api.StaleLease)
	proof := leaseInput(claim.Lease, `,"outcome":"succeeded","provider_receipt_id":"provider-one"`)
	expectProblem(t, workerRequest(f.router(), "PUT", jobsPath+job+"/result", f.sibling, proof), 409, api.StaleLease)
	result := workerRequest(f.router(), "PUT", jobsPath+job+"/result", f.worker, proof)
	statusIs(t, result, 200)
	statusIs(t, workerRequest(f.router(), "PUT", jobsPath+job+"/result", f.worker, proof), 200)
	f.now = f.now.Add(6 * time.Second)
	expectProblem(t, workerRequest(f.router(), "PUT", jobsPath+job+"/result", f.worker, proof), 401, api.Unauthenticated)
}

func TestConnectorLifecycleExpiredDrainAndHardRevocation(t *testing.T) {
	for _, hard := range []bool{false, true} {
		t.Run(map[bool]string{false: "drain expires", true: "credential revoked"}[hard], func(t *testing.T) {
			f := syntheticReplies(t)
			job, claim := beginLifecycleReply(t, f, "uncertain")
			m := fixtureLifecycle(f)
			input := lifecycleInput(operator.Disconnect, operator.Connection, "acct-a")
			applied := applyLifecycleFixture(t, m, "disconnect-a", input)
			if hard {
				delete(f.snap.Credentials, "worker-a")
				saveSnapshot(t, f.home, f.snap)
				proof := leaseInput(claim.Lease, `,"outcome":"succeeded"`)
				expectProblem(t, workerRequest(f.router(), "PUT", jobsPath+job+"/result", f.worker, proof), 401, api.Unauthenticated)
			}
			f.now = applied.Affected[0].DrainUntil.Add(time.Millisecond)
			view, err := m.Get(t.Context(), "disconnect-a")
			if err != nil || len(view.Affected[0].UnknownJobs) != 1 || view.Affected[0].UnknownJobs[0] != job {
				t.Fatalf("uncertain provider effect was lost: %+v %v", view, err)
			}
			purge := previewApply(t, m, lifecycleInput(operator.Purge, operator.Connection, "acct-a"))
			if _, err := m.Apply(t.Context(), "unsafe-purge", purge); !errors.Is(err, ErrLifecycleBlocked) {
				t.Fatalf("purged uncertain work: %v", err)
			}
		})
	}
}

func TestConnectorLifecyclePreviewUninstallAndPurgeFences(t *testing.T) {
	f := syntheticReplies(t)
	m := fixtureLifecycle(f)
	developerFile := filepath.Join(t.TempDir(), "worker.py")
	if err := os.WriteFile(developerFile, []byte("operator checkout"), 0o600); err != nil {
		t.Fatal(err)
	}
	launch := f.snap.Launches["fixture-launch"]
	launch.Executable = developerFile
	f.snap.Launches["fixture-launch"] = launch
	saveSnapshot(t, f.home, f.snap)
	uninstall := lifecycleInput(operator.Uninstall, operator.Launch, "fixture-launch")
	if _, err := m.Apply(t.Context(), "cannot-detach", previewApply(t, m, uninstall)); !errors.Is(err, ErrLifecycleBlocked) {
		t.Fatalf("active launch detached: %v", err)
	}
	prev := previewApply(t, m, lifecycleInput(operator.Disable, operator.App, "fixture-app"))
	f.snap.Connections["new-account"] = f.snap.Connections["acct-b"]
	saveSnapshot(t, f.home, f.snap)
	if _, err := m.Apply(t.Context(), "stale", prev); !errors.Is(err, ErrLifecycleStale) {
		t.Fatalf("stale preview applied: %v", err)
	}
	statusIs(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""), 200)

	// Settle a receipt that the purge may delete without touching the conversation.
	f.complete(t, "past")
	f.answer = ""
	if err := f.svc.maintainReplies(t.Context()); err != nil {
		t.Fatal(err)
	}
	applyLifecycleFixture(t, m, "disable-all", lifecycleInput(operator.Disable, operator.App, "fixture-app"))
	applyLifecycleFixture(t, m, "detach-launch", uninstall)
	if raw, err := os.ReadFile(developerFile); err != nil || string(raw) != "operator checkout" {
		t.Fatalf("developer file changed: %q %v", raw, err)
	}
	purge := applyLifecycleFixture(t, m, "purge-a", lifecycleInput(operator.Purge, operator.Connection, "acct-a"))
	if purge.Preview.Affected[0].Events != 1 || purge.Affected[0].Events != 0 {
		t.Fatalf("purge did not scope its deletion: %+v", purge)
	}
	if _, found, err := f.ledger.lookup(t.Context(), integrationReceiptKey("acct-a", "past")); err != nil || found {
		t.Fatalf("purged receipt remains: %v %v", found, err)
	}
	f.reopen(t)
	// Even a fresh snapshot generation on a different launch cannot reuse a purged connection ID.
	record := f.snap.Connections["acct-a"]
	record.Generation++
	f.snap.Launches["new-launch"] = launch
	record.Launch = "new-launch"
	f.snap.Connections["acct-a"] = record
	token := testCredential(f.snap, "fresh-worker", "acct-a", 9)
	entry := f.snap.Credentials["fresh-worker"]
	entry.Generation = record.Generation
	f.snap.Credentials["fresh-worker"] = entry
	saveSnapshot(t, f.home, f.snap)
	expectProblem(t, workerRequest(f.router(), "GET", selfPath, token, ""), 401, api.Unauthenticated)
}

type cleanupFixture struct {
	present               bool
	inspections, removals int
}

func (f *cleanupFixture) Present(_ context.Context, resource operator.ConnectorLifecycleCleanup) (bool, error) {
	f.inspections++
	if resource.OwnerId != "acct-a" {
		return false, errors.New("unexpected cleanup scope")
	}
	return f.present, nil
}

func (f *cleanupFixture) Remove(_ context.Context, _ operator.ConnectorLifecycleCleanup) error {
	f.removals++
	f.present = false
	return errors.New("provider effect committed, response lost")
}

func TestConnectorLifecycleCleanupResumesWithoutRepeatingProviderEffect(t *testing.T) {
	f := syntheticReplies(t)
	registered := f.snap.Connections["acct-a"]
	registered.CleanupResource = "account-ref"
	f.snap.Connections["acct-a"] = registered
	app := f.snap.Apps["fixture-app"]
	app.CleanupResource = "shared-hook"
	f.snap.Apps["fixture-app"] = app
	saveSnapshot(t, f.home, f.snap)
	m := fixtureLifecycle(f)
	provider := &cleanupFixture{present: true}
	m.cleanup = provider
	input := lifecycleInput(operator.Disconnect, operator.Connection, "acct-a")
	optIn := true
	input.ProviderCleanup = &optIn
	request := previewApply(t, m, input)
	op, err := m.Apply(t.Context(), "cleanup-one", request)
	if err != nil || len(op.Cleanup) != 2 || op.Cleanup[0].Status != "shared_retained" || op.Cleanup[1].Status != "cleanup_pending" {
		t.Fatalf("local action and cleanup were not separated: %+v %v", op, err)
	}
	expectProblem(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""), 401, api.Unauthenticated)
	statusIs(t, workerRequest(f.router(), "GET", selfPath, f.other, ""), 200)
	f.reopen(t)
	m = fixtureLifecycle(f)
	m.cleanup = provider
	op, err = m.Apply(t.Context(), "cleanup-one", request)
	if err != nil || op.Cleanup[1].Status != "completed" || provider.removals != 1 || provider.inspections != 2 {
		t.Fatalf("retry repeated a completed provider effect: %+v %+v %v", op.Cleanup, provider, err)
	}
	changed := request
	changed.Input.HardRevoke = &optIn
	if _, err := m.Apply(t.Context(), "cleanup-one", changed); !errors.Is(err, ErrLifecycleConflict) {
		t.Fatalf("changed idempotent request: %v", err)
	}
}

func TestConnectorLifecyclePurgeKeepsOtherAccountReceipts(t *testing.T) {
	f := syntheticReplies(t)
	record := f.snap.Connections["acct-b"]
	record.Grants.EventTypes = []api.ConnectorWorkerEventType{api.MessageReceived}
	f.snap.Connections["acct-b"] = record
	route := f.snap.Routes["synthetic-inbox"]
	route.Connection, route.Reply = "acct-b", "none"
	f.snap.Routes["sibling-inbox"] = route
	saveSnapshot(t, f.home, f.snap)
	announceEventWorker(t, f.router(), f.other)
	f.complete(t, "purged")
	statusIs(t, workerRequest(f.router(), "PUT", eventBase+"protected", f.other, messageEvent("group-a", "thread", "sibling event")), 202)
	m := fixtureLifecycle(f)
	applyLifecycleFixture(t, m, "disable-a", lifecycleInput(operator.Disable, operator.Connection, "acct-a"))
	applyLifecycleFixture(t, m, "purge-a", lifecycleInput(operator.Purge, operator.Connection, "acct-a"))
	response := workerRequest(f.router(), "GET", eventBase+"protected", f.other, "")
	statusIs(t, response, 200)
	if !strings.Contains(response.Body.String(), `"status":"queued"`) {
		t.Fatal(response.Body.String())
	}
}

func TestConnectorLifecycleAppPauseCoversNewAccounts(t *testing.T) {
	f := syntheticReplies(t)
	m := fixtureLifecycle(f)
	applyLifecycleFixture(t, m, "pause", lifecycleInput(operator.Disable, operator.App, "fixture-app"))
	f.snap.Connections["fresh-account"] = f.snap.Connections["acct-b"]
	token := testCredential(f.snap, "fresh", "fresh-account", 11)
	saveSnapshot(t, f.home, f.snap)
	f.reopen(t)
	m = fixtureLifecycle(f)
	expectProblem(t, workerRequest(f.router(), "GET", selfPath, token, ""), 401, api.Unauthenticated)
	applyLifecycleFixture(t, m, "enable", lifecycleInput(operator.Enable, operator.App, "fixture-app"))
	statusIs(t, workerRequest(f.router(), "GET", selfPath, token, ""), 200)
	expectProblem(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""), 401, api.Unauthenticated)
}

func TestConnectorLifecycleOutcomeEvidenceCannotRequeue(t *testing.T) {
	f := syntheticReplies(t)
	job, claim := beginLifecycleReply(t, f, "uncertain")
	m := fixtureLifecycle(f)
	optIn := true
	input := lifecycleInput(operator.Disconnect, operator.Connection, "acct-a")
	input.HardRevoke = &optIn
	op := applyLifecycleFixture(t, m, "detach", input)
	if len(op.Affected[0].UnknownAttempts) != 1 || op.Affected[0].UnknownAttempts[0].ExecutionAttempt != claim.Lease.Attempt {
		t.Fatalf("missing operator attempt reference: %+v", op.Affected)
	}
	bad := operator.ConnectorLifecycleEvidence{Outcome: "confirmed_unsent", EvidenceRef: "eventually-absent"}
	if _, err := m.SettleOutcome(t.Context(), "detach", job, bad); !errors.Is(err, ErrLifecycleEvidence) {
		t.Fatalf("unsigned absence settled work: %v", err)
	}
	attempt := op.Affected[0].UnknownAttempts[0].ExecutionAttempt
	statement := []byte(fmt.Sprintf("karta-synthetic-reply-v1\n%s\n%d\nsealed_unsent\n", job, attempt))
	valid := operator.ConnectorLifecycleEvidence{Outcome: "confirmed_unsent", EvidenceRef: base64.RawURLEncoding.EncodeToString(ed25519.Sign(f.private, statement))}
	f.reopen(t)
	m = fixtureLifecycle(f)
	for range 2 {
		out, err := m.SettleOutcome(t.Context(), "detach", job, valid)
		if err != nil || len(out.Affected[0].UnknownJobs) != 0 {
			t.Fatalf("durable settlement: %+v %v", out, err)
		}
	}
	if view, err := f.ledger.lookupJob(t.Context(), "integration:acct-a", job); err != nil || view.Status != "cancelled" {
		t.Fatalf("settlement reopened delivery: %+v %v", view, err)
	}
	applyLifecycleFixture(t, m, "purge", lifecycleInput(operator.Purge, operator.Connection, "acct-a"))
}

func TestConnectorLifecycleOlderOperationExcludesNewGeneration(t *testing.T) {
	f := syntheticReplies(t)
	m := fixtureLifecycle(f)
	applyLifecycleFixture(t, m, "disable-old", lifecycleInput(operator.Disable, operator.Connection, "acct-a"))
	record := f.snap.Connections["acct-a"]
	record.Generation++
	f.snap.Connections["acct-a"] = record
	token := testCredential(f.snap, "new-worker", "acct-a", 10)
	credential := f.snap.Credentials["new-worker"]
	credential.Generation = record.Generation
	f.snap.Credentials["new-worker"] = credential
	saveSnapshot(t, f.home, f.snap)
	announceEventWorker(t, f.router(), token)
	statusIs(t, workerRequest(f.router(), "PUT", eventBase+"fresh", token, messageEvent("group-a", "t", "new generation")), 202)
	old, err := m.Get(t.Context(), "disable-old")
	if err != nil || old.Affected[0].PendingEvents != 0 || old.Affected[0].Events != 0 || old.Affected[0].Generation != 1 {
		t.Fatalf("old operation was refreshed from new-generation work: %+v %v", old, err)
	}
}

func TestConnectorLifecycleReassignedProviderResourceIsRetained(t *testing.T) {
	f := syntheticReplies(t)
	a := f.snap.Connections["acct-a"]
	a.CleanupResource = "account-ref"
	f.snap.Connections["acct-a"] = a
	saveSnapshot(t, f.home, f.snap)
	m := fixtureLifecycle(f)
	provider := &cleanupFixture{present: true}
	m.cleanup = provider
	input := lifecycleInput(operator.Disconnect, operator.Connection, "acct-a")
	optIn := true
	input.ProviderCleanup = &optIn
	request := previewApply(t, m, input)
	if _, err := m.Apply(t.Context(), "cleanup-one", request); err != nil {
		t.Fatal(err)
	}
	b := f.snap.Connections["acct-b"]
	b.CleanupResource = a.CleanupResource
	f.snap.Connections["acct-b"] = b
	saveSnapshot(t, f.home, f.snap)
	out, err := m.Apply(t.Context(), "cleanup-one", request)
	if err != nil || out.Cleanup[0].Status != "shared_retained" || provider.inspections != 1 || provider.removals != 1 {
		t.Fatalf("reassigned resource was sent to provider cleanup: %+v %+v %v", out, provider, err)
	}
}

func TestConnectorLifecycleEmptyAppPauseDoesNotAffectSiblingApp(t *testing.T) {
	f := syntheticReplies(t)
	m := fixtureLifecycle(f)
	f.snap.Apps["empty-app"] = f.snap.Apps["fixture-app"]
	saveSnapshot(t, f.home, f.snap)
	paused := applyLifecycleFixture(t, m, "pause-empty", lifecycleInput(operator.Disable, operator.App, "empty-app"))
	if len(paused.Affected) != 0 {
		t.Fatalf("empty app preview included other accounts: %+v", paused.Affected)
	}
	newAccount := f.snap.Connections["acct-b"]
	newAccount.App = "empty-app"
	f.snap.Connections["new-account"] = newAccount
	token := testCredential(f.snap, "new-account-worker", "new-account", 17)
	saveSnapshot(t, f.home, f.snap)
	expectProblem(t, workerRequest(f.router(), "GET", selfPath, token, ""), 401, api.Unauthenticated)
	statusIs(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""), 200)
}

func TestConnectorLifecyclePurgeSeesNewerWorkAfterRegistrationRemoval(t *testing.T) {
	f := syntheticReplies(t)
	m := fixtureLifecycle(f)
	applyLifecycleFixture(t, m, "disable-old", lifecycleInput(operator.Disable, operator.Connection, "acct-a"))
	record := f.snap.Connections["acct-a"]
	record.Generation++
	f.snap.Connections["acct-a"] = record
	f.worker = testCredential(f.snap, "worker-new", "acct-a", 12)
	credential := f.snap.Credentials["worker-new"]
	credential.Generation = record.Generation
	f.snap.Credentials["worker-new"] = credential
	saveSnapshot(t, f.home, f.snap)
	announceEventWorker(t, f.router(), f.worker)
	job, _ := beginLifecycleReply(t, f, "new-generation")
	delete(f.snap.Connections, "acct-a")
	for id, route := range f.snap.Routes {
		if route.Connection == "acct-a" {
			delete(f.snap.Routes, id)
		}
	}
	for id, credential := range f.snap.Credentials {
		if credential.Connection == "acct-a" {
			delete(f.snap.Credentials, id)
		}
	}
	saveSnapshot(t, f.home, f.snap)
	input := lifecycleInput(operator.Purge, operator.Connection, "acct-a")
	preview, err := m.Preview(t.Context(), input)
	if err != nil || len(preview.Blockers) != 1 || preview.Affected[0].Generation != 2 || preview.Affected[0].BegunJobs != 1 {
		t.Fatalf("purge preview hid newer work: %+v %v", preview, err)
	}
	if _, err := m.Apply(t.Context(), "purge-new", operator.ConnectorLifecycleApply{Input: input, Revision: preview.Revision}); !errors.Is(err, ErrLifecycleBlocked) {
		t.Fatalf("purged a newer provider attempt after registration removal: %v", err)
	}
	f.now = f.now.Add(11 * time.Second)
	view, err := f.ledger.lookupJob(t.Context(), "integration:acct-a", job)
	if err != nil || view.Status != "unknown" {
		t.Fatalf("unresolved provider attempt was erased: %+v %v", view, err)
	}
}
