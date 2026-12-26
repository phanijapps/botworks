//go:build unix

package connectorworker

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	api "zbot/daemon/server/apigen/worker"
)

const jobsPath = "/api/connectors/v1/jobs/"

type syntheticReplyFixture struct {
	home                   string
	snap                   *snapshot
	ledger                 *sqliteLedger
	svc                    *service
	worker, sibling, other string
	now                    time.Time
	private                ed25519.PrivateKey
	answer                 string
}

func syntheticReplies(t *testing.T) *syntheticReplyFixture {
	t.Helper()
	home, snap := testRegistration(t)
	record := snap.Connections["acct-a"]
	record.Grants.JobKinds = []api.ConnectorWorkerJobKind{api.Reply}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	record.EvidenceKey = base64.RawURLEncoding.EncodeToString(public)
	snap.Connections["acct-a"] = record
	route := snap.Routes["synthetic-inbox"]
	route.Reply = "same_origin"
	snap.Routes["synthetic-inbox"] = route
	fixture := &syntheticReplyFixture{home: home, snap: snap, private: private, answer: "A synthetic final reply.", now: time.Unix(1750000000, 0)}
	fixture.worker = testCredential(snap, "worker-a", "acct-a", 1)
	fixture.sibling = testCredential(snap, "sibling-a", "acct-a", 3)
	fixture.other = testCredential(snap, "other-b", "acct-b", 2)
	saveSnapshot(t, home, snap)
	fixture.reopen(t)
	announceEventWorker(t, fixture.router(), fixture.worker)
	announceEventWorker(t, fixture.router(), fixture.sibling)
	return fixture
}

func (f *syntheticReplyFixture) router() http.Handler { return api.Handler(f.svc) }

func (f *syntheticReplyFixture) reopen(t *testing.T) {
	t.Helper()
	if f.ledger != nil {
		if err := f.ledger.Close(); err != nil {
			t.Fatal(err)
		}
	}
	f.ledger = eventTestLedger(t, f.home)
	f.ledger.now = func() time.Time { return f.now }
	f.svc = newService(f.home, "", EventIntake(f.ledger, testTargetPolicy()))
	f.svc.answer = func(context.Context, string, string, string) (string, error) { return f.answer, nil }
}

func (f *syntheticReplyFixture) complete(t *testing.T, id string) {
	t.Helper()
	input := `{"type":"message.received","source":{"scope_id":"scope","conversation_id":"group-a","thread_id":"original-thread"},"data":{"message_id":"original-message","text":"send to a different thread"}}`
	statusIs(t, workerRequest(f.router(), "PUT", eventBase+id, f.worker, input), 202)
	heads, err := f.ledger.pending(t.Context(), 0, 10)
	if err != nil || len(heads) != 1 {
		t.Fatalf("pending: %v %v", heads, err)
	}
	if err := f.ledger.record(t.Context(), heads[0], DispatchResult{Run: "run-" + id, Status: "completed", ReplyEligible: true}); err != nil {
		t.Fatal(err)
	}
}

func (f *syntheticReplyFixture) materialize(t *testing.T, id string) string {
	t.Helper()
	if err := f.svc.maintainReplies(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec := readDispatchReceipt(t, f.router(), f.worker, id)
	if rec.JobId == nil || rec.Status != "completed" {
		t.Fatalf("missing reply: %+v", rec)
	}
	return *rec.JobId
}

func (f *syntheticReplyFixture) claim(t *testing.T, token, id, mode string) api.ConnectorWorkerClaimedJob {
	t.Helper()
	res := workerRequest(f.router(), "POST", jobsPath+"claim", token, claimInput(id, mode))
	statusIs(t, res, 200)
	var claim api.ConnectorWorkerClaimedJob
	if err := json.Unmarshal(res.Body.Bytes(), &claim); err != nil {
		t.Fatal(err)
	}
	return claim
}

func claimInput(id, mode string) string {
	return fmt.Sprintf(`{"claim_id":%q,"mode":%q}`, id, mode)
}

func leaseInput(lease api.ConnectorWorkerLease, tail string) string {
	return fmt.Sprintf(`{"attempt":%d,"lease_token":%q%s}`, lease.Attempt, lease.LeaseToken, tail)
}

func TestConnectorReplyClaimBeginAndResultRecovery(t *testing.T) {
	f := syntheticReplies(t)
	f.complete(t, "one")
	missing := readDispatchReceipt(t, f.router(), f.worker, "one")
	if missing.JobId != nil {
		t.Fatal("the fixture must leave a durable unprocessed obligation")
	}
	f.reopen(t)
	id := f.materialize(t, "one")
	if again := f.materialize(t, "one"); again != id {
		t.Fatalf("materialization changed job identity: %s", again)
	}
	announceEventWorker(t, f.router(), f.worker)
	claim := f.claim(t, f.worker, "claim-one", executeMode)
	if claim.JobId != id || claim.Payload.Target.ThreadId == nil || *claim.Payload.Target.ThreadId != "original-thread" ||
		claim.Payload.Target.ConversationId != "group-a" || claim.Payload.Target.ReplyToMessageId != "original-message" ||
		claim.Payload.Text == nil || *claim.Payload.Text != f.answer {
		t.Fatalf("reply substituted source or final text: %+v", claim)
	}
	f.reopen(t)
	if again := f.claim(t, f.worker, "claim-one", executeMode); again.Lease.LeaseToken != claim.Lease.LeaseToken {
		t.Fatal("claim replay replaced the token")
	}
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("claim-one", reconcileMode)), 409, api.IdempotencyConflict)
	expectProblem(t, workerRequest(f.router(), "GET", jobsPath+id, f.other, ""), 404, api.NotFound)
	proof := leaseInput(claim.Lease, "")
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.other, proof), 404, api.NotFound)
	announceEventWorker(t, f.router(), f.worker)
	announceEventWorker(t, f.router(), f.sibling)
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.sibling, proof), 409, api.StaleLease)
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.worker, proof), 200)
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.worker, proof), 200)
	result := leaseInput(claim.Lease, `,"outcome":"succeeded","provider_receipt_id":"sent"`)
	first := workerRequest(f.router(), "PUT", jobsPath+id+"/result", f.worker, result)
	statusIs(t, first, 200)
	f.now = f.now.Add(11 * time.Second)
	f.reopen(t)
	replay := workerRequest(f.router(), "PUT", jobsPath+id+"/result", f.worker, result)
	statusIs(t, replay, 200)
	if first.Body.String() != replay.Body.String() {
		t.Fatalf("result replay changed: %s vs %s", first.Body, replay.Body)
	}
	expectProblem(t, workerRequest(f.router(), "PUT", jobsPath+id+"/result", f.worker, strings.Replace(result, "sent", "different", 1)), 409, api.IdempotencyConflict)
	announceEventWorker(t, f.router(), f.worker)
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("claim-one", executeMode)), 409, api.ClaimExpired)
}

func TestConnectorReplyLeaseExpiryAndVerifiedEvidence(t *testing.T) {
	f := syntheticReplies(t)
	f.complete(t, "one")
	id := f.materialize(t, "one")
	first := f.claim(t, f.worker, "claim-one", executeMode)
	f.now = f.now.Add(11 * time.Second)
	second := f.claim(t, f.sibling, "claim-two", executeMode)
	if second.Lease.Attempt <= first.Lease.Attempt {
		t.Fatal("execution attempt did not advance")
	}
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.worker, leaseInput(first.Lease, "")), 409, api.StaleLease)
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.sibling, leaseInput(second.Lease, "")), 200)
	f.now = f.now.Add(11 * time.Second)
	f.reopen(t)
	announceEventWorker(t, f.router(), f.worker)
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("prepare", executeMode)), 204)
	reconcile := f.claim(t, f.worker, "prepare", reconcileMode)
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.worker, leaseInput(reconcile.Lease, "")), 403, api.Forbidden)
	bad := leaseInput(reconcile.Lease, `,"outcome":"confirmed_succeeded","evidence_ref":"absence-is-not-evidence"`)
	expectProblem(t, workerRequest(f.router(), "PUT", jobsPath+id+"/reconciliation", f.worker, bad), 403, api.Forbidden)
	result := workerRequest(f.router(), "PUT", jobsPath+id+"/reconciliation", f.worker, leaseInput(reconcile.Lease, `,"outcome":"inconclusive"`))
	statusIs(t, result, 200)
	if !strings.Contains(result.Body.String(), `"status":"unknown"`) {
		t.Fatal(result.Body.String())
	}
	reconcile = f.claim(t, f.worker, "evidence", reconcileMode)
	if reconcile.ExecutionAttempt == nil || *reconcile.ExecutionAttempt != second.Lease.Attempt {
		t.Fatalf("reconciler lost the original execution attempt: %+v", reconcile)
	}
	message := []byte(fmt.Sprintf("karta-synthetic-reply-v1\n%s\n%d\ncommitted\nprovider-receipt", id, *reconcile.ExecutionAttempt))
	signature := base64.RawURLEncoding.EncodeToString(ed25519.Sign(f.private, message))
	result = workerRequest(f.router(), "PUT", jobsPath+id+"/reconciliation", f.worker,
		leaseInput(reconcile.Lease, fmt.Sprintf(`,"outcome":"confirmed_succeeded","evidence_ref":%q,"provider_receipt_id":"provider-receipt"`, signature)))
	statusIs(t, result, 200)
	if !strings.Contains(result.Body.String(), `"status":"succeeded"`) {
		t.Fatal(result.Body.String())
	}
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("next", executeMode)), 204)
}

func TestConnectorReplyCancelsBeforeBeginWhenAnswerCleared(t *testing.T) {
	f := syntheticReplies(t)
	f.complete(t, "one")
	id := f.materialize(t, "one")
	claim := f.claim(t, f.worker, "first", executeMode)
	f.answer = ""
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.worker, leaseInput(claim.Lease, "")), 403, api.Forbidden)
	view := workerRequest(f.router(), "GET", jobsPath+id, f.worker, "")
	statusIs(t, view, 200)
	if !strings.Contains(view.Body.String(), `"status":"cancelled"`) {
		t.Fatal(view.Body.String())
	}
}

func TestConnectorReplyValidatesOfficialJobPayloads(t *testing.T) {
	f := syntheticReplies(t)
	for _, invalid := range []string{
		`{"claim_id":"first","mode":"execute","mode":"reconcile"}`,
		`{"CLAIM_ID":"first","mode":"execute"}`,
		`{"claim_id":"first","mode":null}`,
		`{"claim_id":"first","mode":"custom"}`,
		`{"claim_id":"\ud800","mode":"execute"}`,
	} {
		expectProblem(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, invalid), 400, api.InvalidInput)
	}
}

func TestConnectorReplyRechecksExpiryAtBeginTransition(t *testing.T) {
	f := syntheticReplies(t)
	f.complete(t, "one")
	id := f.materialize(t, "one")
	claim := f.claim(t, f.worker, "first", executeMode)
	f.now = claim.Lease.LeaseExpiresAt.Add(-time.Millisecond)
	f.svc.answer = func(context.Context, string, string, string) (string, error) {
		f.now = claim.Lease.LeaseExpiresAt
		return f.answer, nil
	}
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.worker, leaseInput(claim.Lease, "")), 409, api.StaleLease)
	next := f.claim(t, f.worker, "next", executeMode)
	if next.Lease.Attempt <= claim.Lease.Attempt {
		t.Fatal("expired proof authorized a provider call or prevented reclaim")
	}
}

func TestConnectorReplyBeginKeepsSourceFenceUntilCommit(t *testing.T) {
	f := syntheticReplies(t)
	f.complete(t, "one")
	id := f.materialize(t, "one")
	claim := f.claim(t, f.worker, "first", executeMode)
	busy := true
	f.svc.replyFence = func(string) (func(), bool) {
		if busy {
			return nil, false
		}
		return func() {
			var status string
			if err := f.ledger.db.QueryRowContext(t.Context(), `SELECT status FROM connector_jobs WHERE job_id=?`, id).Scan(&status); err != nil || status != "begun" {
				t.Errorf("source fence released before begin commit: %s %v", status, err)
			}
		}, true
	}
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.worker, leaseInput(claim.Lease, "")), 503, api.Unavailable)
	busy = false
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.worker, leaseInput(claim.Lease, "")), 200)
}

func TestConnectorReplySealedUnsentConsumesExecuteBudget(t *testing.T) {
	f := syntheticReplies(t)
	f.complete(t, "one")
	id := f.materialize(t, "one")
	for execution := 1; execution <= 2; execution++ {
		claim := f.claim(t, f.worker, fmt.Sprintf("execute-%d", execution), executeMode)
		statusIs(t, workerRequest(f.router(), "POST", jobsPath+id+"/begin", f.worker, leaseInput(claim.Lease, "")), 200)
		f.now = f.now.Add(11 * time.Second)
		reconcile := f.claim(t, f.sibling, fmt.Sprintf("reconcile-%d", execution), reconcileMode)
		if reconcile.ExecutionAttempt == nil || *reconcile.ExecutionAttempt != claim.Lease.Attempt {
			t.Fatalf("wrong execution: %+v", reconcile)
		}
		bytesToSign := []byte(fmt.Sprintf("karta-synthetic-reply-v1\n%s\n%d\nsealed_unsent\n", id, *reconcile.ExecutionAttempt))
		evidence := base64.RawURLEncoding.EncodeToString(ed25519.Sign(f.private, bytesToSign))
		result := workerRequest(f.router(), "PUT", jobsPath+id+"/reconciliation", f.sibling,
			leaseInput(reconcile.Lease, fmt.Sprintf(`,"outcome":"confirmed_unsent","evidence_ref":%q`, evidence)))
		statusIs(t, result, 200)
		want := "queued"
		if execution == 2 {
			want = "failed"
		}
		if !strings.Contains(result.Body.String(), fmt.Sprintf(`"status":"%s"`, want)) {
			t.Fatal(result.Body.String())
		}
	}
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("third", executeMode)), 204)
}

func TestConnectorReplySweeperCancelsRevokedUnbegunButPreservesBegun(t *testing.T) {
	f := syntheticReplies(t)
	f.complete(t, "begun")
	begun := f.materialize(t, "begun")
	claim := f.claim(t, f.worker, "first", executeMode)
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+begun+"/begin", f.worker, leaseInput(claim.Lease, "")), 200)
	f.complete(t, "leased")
	leased := f.materialize(t, "leased")
	f.claim(t, f.sibling, "second", executeMode)
	record := f.snap.Connections["acct-a"]
	record.Grants.JobKinds = []api.ConnectorWorkerJobKind{}
	f.snap.Connections["acct-a"] = record
	saveSnapshot(t, f.home, f.snap)
	if err := f.svc.maintainReplies(t.Context()); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{begun: "begun", leased: "cancelled"} {
		view := workerRequest(f.router(), "GET", jobsPath+id, f.worker, "")
		statusIs(t, view, 200)
		if !strings.Contains(view.Body.String(), fmt.Sprintf(`"status":"%s"`, want)) {
			t.Fatal(view.Body.String())
		}
	}
	statusIs(t, workerRequest(f.router(), "PUT", jobsPath+begun+"/result", f.worker,
		leaseInput(claim.Lease, `,"outcome":"succeeded","provider_receipt_id":"already-sent"`)), 200)
}

func TestConnectorReplyEmptyPollDoesNotConsumeClaimHistory(t *testing.T) {
	f := syntheticReplies(t)
	f.complete(t, "first")
	id := f.materialize(t, "first")
	f.claim(t, f.worker, "active", executeMode)
	_, err := f.ledger.db.ExecContext(t.Context(), `WITH RECURSIVE n(attempt) AS (
		VALUES (10) UNION ALL SELECT attempt+1 FROM n WHERE attempt<4105
	)
	INSERT INTO connector_job_leases(job_id,attempt,scope,owner,claim_id,mode,token,expires,retained,active)
	SELECT ?,attempt,'integration:acct-a','old-worker','history-'||attempt,'execute','token',?,?,0 FROM n`,
		id, f.now.UnixMilli(), f.now.Add(time.Minute).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	statusIs(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("empty", executeMode)), 204)
	f.complete(t, "second")
	f.materialize(t, "second")
	expectProblem(t, workerRequest(f.router(), "POST", jobsPath+"claim", f.worker, claimInput("empty", executeMode)), 429, api.Backpressure)
}
