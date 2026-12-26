//go:build unix

package connectorworker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	operator "zbot/daemon/server/apigen"
	api "zbot/daemon/server/apigen/worker"
	"zbot/zh/domain"
)

const actionManifest = `{"protocol_version":1,"event_types":[],"job_kinds":["action"],"actions":[{"name":"records.lookup","version":1},{"name":"records.create","version":1}]}`
const actionInput = `{"connection":"acct-a","scope":"collection","operation":{"name":"records.lookup","version":1},"input":{"record_id":"item-1"}}`

func actionFixture(t *testing.T) *syntheticReplyFixture {
	t.Helper()
	f := syntheticReplies(t)
	def := f.snap.Definitions["synthetic"]
	schema := json.RawMessage(`{
		"type": "object",
		"required": ["record_id"],
		"properties": {"record_id": {"type": "string"}},
		"additionalProperties": false
	}`)
	op := api.ConnectorWorkerActionVersion{Name: "records.lookup", Version: 1}
	write := api.ConnectorWorkerActionVersion{Name: "records.create", Version: 1}
	def.Actions = []actionDefinition{
		{Operation: op, Effect: "read", Input: schema, Result: schema, InputBytes: 128, ResultBytes: 128},
		{Operation: write, Effect: "write", Input: schema, Result: schema, InputBytes: 128, ResultBytes: 128},
	}
	f.snap.Definitions["synthetic"] = def
	record := f.snap.Connections["acct-a"]
	record.Grants.JobKinds = append(record.Grants.JobKinds, api.Action)
	record.ActionGrants = []actionGrant{{Operation: op, Agent: "lead", Scope: "collection", Revision: 1}}
	f.snap.Connections["acct-a"] = record
	raw, err := json.MarshalIndent(f.snap, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.home, snapshotFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	statusIs(t, workerRequest(f.router(), "PUT", manifestPath, f.worker, actionManifest), 200)
	return f
}

func invokeTestAction(t *testing.T, f *syntheticReplyFixture) (domain.ConnectorActionCall, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	call := domain.ConnectorActionCall{Execution: "execution", Invocation: "tool-call", Agent: "lead", RootAgent: "lead", Request: json.RawMessage(actionInput)}
	done := make(chan error, 1)
	go func() {
		result, err := f.svc.invokeAction(ctx, call)
		if err == nil && string(result) != `{"record_id":"item-1"}` {
			err = errors.New("action result changed")
		}
		done <- err
	}()
	return call, done
}

func claimTestAction(t *testing.T, f *syntheticReplyFixture) api.ConnectorWorkerClaimedJob {
	t.Helper()
	var claimed api.ConnectorWorkerClaimedJob
	var response *httptest.ResponseRecorder
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		response = workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("lease-action", executeMode))
		if response.Code != 204 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	statusIs(t, response, 200)
	if err := json.Unmarshal(response.Body.Bytes(), &claimed); err != nil {
		t.Fatal(err)
	}
	if claimed.Payload.Action == nil || claimed.Kind != api.Action || claimed.OriginEventId != nil || claimed.Payload.Text != nil ||
		claimed.Payload.Action.Scope != "collection" || claimed.InvocationId == nil {
		t.Fatalf("invalid action envelope: %s", response.Body)
	}
	return claimed
}

func TestScopedActionAuthorizationAndRecovery(t *testing.T) {
	f := actionFixture(t)
	denials := []domain.ConnectorActionCall{
		{Agent: "lead", RootAgent: "lead", Request: json.RawMessage(strings.ReplaceAll(actionInput, "records.lookup", "records.create"))},
		{Agent: "child", RootAgent: "lead", Request: json.RawMessage(actionInput)},
		{Agent: "lead", RootAgent: "different-root", Request: json.RawMessage(actionInput)},
		{Agent: "lead", RootAgent: "lead", Request: json.RawMessage(strings.ReplaceAll(actionInput, "acct-a", "acct-b"))},
		{Agent: "lead", RootAgent: "lead", LocalOnly: true, Request: json.RawMessage(actionInput)},
	}
	for _, call := range denials {
		call.Execution, call.Invocation = "execution", "denied"
		if _, err := f.svc.invokeAction(t.Context(), call); !errors.Is(err, actionFailure("action_denied")) {
			t.Fatalf("invocation should be denied: %v", err)
		}
	}
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("no-denied-jobs", executeMode)), 204)
	call, done := invokeTestAction(t, f)
	claimed := claimTestAction(t, f)
	path := jobsPath + claimed.JobId
	expectProblem(t, workerRequest(f.router(), "GET", path, f.sibling, ""), 404, api.NotFound)
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.sibling, claimInput("reply-only", executeMode)), 204)
	changed := call
	changed.Request = json.RawMessage(strings.ReplaceAll(actionInput, "item-1", "item-2"))
	if _, err := f.svc.invokeAction(t.Context(), changed); !errors.Is(err, actionFailure(jobConflict)) {
		t.Fatalf("same invocation accepted a different input: %v", err)
	}
	statusIs(t, workerRequest(f.router(), "POST", path+"/begin", f.worker, leaseInput(claimed.Lease, "")), 200)
	result := leaseInput(claimed.Lease, `,"outcome":"succeeded","result":{"record_id":"item-1"}`)
	first := workerRequest(f.router(), "PUT", path+"/result", f.worker, result)
	second := workerRequest(f.router(), "PUT", path+"/result", f.worker, result)
	statusIs(t, first, 200)
	statusIs(t, second, 200)
	if first.Body.String() != second.Body.String() || strings.Contains(first.Body.String(), "item-1") {
		t.Fatal("result acknowledgment changed or exposed private data")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.svc.mu.Lock()
	clear(f.svc.manifests)
	f.svc.mu.Unlock()
	if recovered, err := f.svc.invokeAction(t.Context(), call); err != nil || string(recovered) != `{"record_id":"item-1"}` {
		t.Fatalf("durable result replay failed: %s %v", recovered, err)
	}
	statusIs(t, workerRequest(f.router(), "PUT", manifestPath, f.worker, actionManifest), 200)
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("no-repeat", executeMode)), 204)
}

func TestScopedActionResultCutoffs(t *testing.T) {
	for _, mode := range []string{"revoked", "malformed", "lost", "revoked-after-begin"} {
		t.Run(mode, func(t *testing.T) {
			f := actionFixture(t)
			var now atomic.Int64
			now.Store(f.now.UnixMilli())
			f.ledger.now = func() time.Time { return time.UnixMilli(now.Load()) }
			_, done := invokeTestAction(t, f)
			claimed := claimTestAction(t, f)
			path := jobsPath + claimed.JobId
			revoke := func() {
				record := f.snap.Connections["acct-a"]
				record.ActionGrants[0].Revision++
				f.snap.Connections["acct-a"] = record
				saveSnapshot(t, f.home, f.snap)
			}
			if mode == "revoked" {
				revoke()
				if res := workerRequest(f.router(), "POST", path+"/begin", f.worker, leaseInput(claimed.Lease, "")); res.Code == 200 {
					t.Fatal("revoked lease authorized a provider call")
				}
				if err := <-done; !errors.Is(err, actionFailure("action_denied")) {
					t.Fatalf("revoked action returned %v", err)
				}
				return
			}
			statusIs(t, workerRequest(f.router(), "POST", path+"/begin", f.worker, leaseInput(claimed.Lease, "")), 200)
			switch mode {
			case "revoked-after-begin":
				revoke()
				report := leaseInput(claimed.Lease, `,"outcome":"succeeded","result":{"record_id":"item-1"}`)
				res := workerRequest(f.router(), "PUT", path+"/result", f.worker, report)
				statusIs(t, res, 200)
				if !strings.Contains(res.Body.String(), "result_withheld") || strings.Contains(res.Body.String(), "item-1") {
					t.Fatalf("cutoff did not withhold the output: %s", res.Body)
				}
				if err := <-done; !errors.Is(err, actionFailure("action_denied")) {
					t.Fatalf("revoked action returned %v", err)
				}
			case "malformed":
				report := leaseInput(claimed.Lease, `,"outcome":"succeeded","result":{"bad":"sensitive"}`)
				res := workerRequest(f.router(), "PUT", path+"/result", f.worker, report)
				statusIs(t, res, 200)
				if strings.Contains(res.Body.String(), "sensitive") {
					t.Fatal("malformed result leaked")
				}
				if err := <-done; !errors.Is(err, actionFailure("invalid_result")) {
					t.Fatalf("caller did not receive invalid_result: %v", err)
				}
			case "lost":
				now.Store(claimed.Lease.LeaseExpiresAt.Add(time.Millisecond).UnixMilli())
				if err := <-done; !errors.Is(err, actionFailure("result_unavailable")) {
					t.Fatalf("expired execution returned %v", err)
				}
				statusIs(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("no-repeat", executeMode)), 204)
			}
		})
	}
}

func TestScopedActionSchemaStaysOffline(t *testing.T) {
	if _, err := compileActionSchema(json.RawMessage(`{"$ref":"https://example.invalid/external"}`)); err == nil {
		t.Fatal("unregistered network schema was accepted")
	}
	raw := json.RawMessage(`{"type":"object","$defs":{"identifier":{"type":"string"}},"properties":{"record_id":{"$ref":"#/$defs/identifier"}}}`)
	if schema, err := compileActionSchema(raw); err != nil || schema == nil {
		t.Fatalf("local reference failed: %v", err)
	}
}

func TestScopedActionRejectsSchemaReplacementAtSameVersion(t *testing.T) {
	f := actionFixture(t)
	def := f.snap.Definitions["synthetic"]
	def.Actions[0].Result = json.RawMessage(`{"type":"object","required":["different"]}`)
	f.snap.Definitions["synthetic"] = def
	saveSnapshot(t, f.home, f.snap)
	expectProblem(t, workerRequest(f.router(), "GET", selfPath, f.worker, ""), 503, api.Unavailable)
}

func TestScopedActionLifecycleDrainsBegunRead(t *testing.T) {
	f := actionFixture(t)
	_, done := invokeTestAction(t, f)
	claimed := claimTestAction(t, f)
	path := jobsPath + claimed.JobId
	statusIs(t, workerRequest(f.router(), "POST", path+"/begin", f.worker, leaseInput(claimed.Lease, "")), 200)
	m := fixtureLifecycle(f)
	operation := applyLifecycleFixture(t, m, "disable-action", lifecycleInput(operator.Disable, operator.Connection, "acct-a"))
	if operation.Affected[0].BegunJobs != 1 || operation.Affected[0].DrainUntil == nil || operation.Affected[0].Events != 0 {
		t.Fatalf("action-only drain has incorrect preview: %+v", operation.Affected)
	}
	report := leaseInput(claimed.Lease, `,"outcome":"succeeded","result":{"record_id":"item-1"}`)
	response := workerRequest(f.router(), "PUT", path+"/result", f.worker, report)
	statusIs(t, response, 200)
	if !strings.Contains(response.Body.String(), "result_withheld") {
		t.Fatalf("drain disclosed the result: %s", response.Body)
	}
	if err := <-done; !errors.Is(err, actionFailure("action_denied")) {
		t.Fatalf("disabled action returned %v", err)
	}
}

func TestScopedActionAndReplySharePendingBudget(t *testing.T) {
	f := actionFixture(t)
	announceEventWorker(t, f.router(), f.worker)
	f.complete(t, "pending-reply")
	scope := integrationReceiptKey("acct-a", "").scope
	pin := actionBinding{Invocation: "one", Execution: "run", Digest: "digest", Deadline: f.now.Add(time.Second).UnixMilli()}
	data := json.RawMessage(`{"record_id":"item-1"}`)
	if err := f.ledger.admitAction(t.Context(), "one", scope, pin, data, true, 1, 1, 120); !errors.Is(err, claimPressure) {
		t.Fatalf("action did not account for reserved reply capacity: %v", err)
	}
	if err := f.ledger.admitAction(t.Context(), "one", scope, pin, data, true, 2, 1, 120); err != nil {
		t.Fatal(err)
	}
	other := pin
	other.Invocation, other.Digest = "two", "other-digest"
	if err := f.ledger.admitAction(t.Context(), "two", scope, other, data, true, 2, 1, 120); !errors.Is(err, claimPressure) {
		t.Fatalf("second action exceeded the combined budget: %v", err)
	}
}
