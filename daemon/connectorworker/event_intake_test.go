//go:build unix

package connectorworker

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	api "zbot/daemon/server/apigen/worker"
)

const eventBase = "/api/connectors/v1/events/"

func messageEvent(conversation, thread, text string) string {
	return fmt.Sprintf(`{"type":"message.received","source":{"conversation_id":%q,"thread_id":%q},"data":{"message_id":"p-1","text":%q}}`, conversation, thread, text)
}

func eventTestLedger(t *testing.T, home string) *sqliteLedger {
	t.Helper()
	ledger, err := OpenLedger(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	return ledger
}

func testTargetPolicy() TargetPolicy {
	return TargetPolicy{
		ResolveResume: func(_ context.Context, ref string) (string, string, bool) {
			return ref + "-id", "ward-id", ref == "lead"
		},
		Resolve: func(_ context.Context, ref string) (string, string, bool) {
			return ref, "test-ward", ref == "lead"
		},
		CheckSession: func(_ context.Context, _, _, _ string) (bool, error) { return true, nil },
	}
}

func announceEventWorker(t *testing.T, h http.Handler, token string) {
	t.Helper()
	if response := workerRequest(h, "PUT", manifestPath, token, manifestV1); response.Code != 200 {
		t.Fatalf("announce: %d %s", response.Code, response.Body.String())
	}
}

func statusIs(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status %d, want %d: %s", response.Code, status, response.Body.String())
	}
}

func TestConnectorEventAcceptLookupAndReplay(t *testing.T) {
	home, snapshot := testRegistration(t)
	a := testCredential(snapshot, "worker-a", "acct-a", 1)
	b := testCredential(snapshot, "worker-b", "acct-b", 2)
	saveSnapshot(t, home, snapshot)
	ledger := eventTestLedger(t, home)
	handler := Handler(home, "", EventIntake(ledger, testTargetPolicy()))
	event := messageEvent("group-a", "thread-1", "$different-agent Café 🧪")
	path := eventBase + "event-a"
	expectProblem(t, workerRequest(handler, "PUT", path, a, event), 403, api.Forbidden)
	announceEventWorker(t, handler, a)
	fresh := workerRequest(handler, "PUT", path, a, event)
	statusIs(t, fresh, 202)
	if strings.TrimSpace(fresh.Body.String()) != `{"event_id":"event-a","status":"queued"}` {
		t.Fatal(fresh.Body.String())
	}
	escaped := strings.ReplaceAll(strings.ReplaceAll(event, "é", `\u00e9`), "🧪", `\ud83e\uddea`)
	statusIs(t, workerRequest(handler, "PUT", path, a, escaped), 200)
	expectProblem(t, workerRequest(handler, "PUT", path, a, strings.Replace(event, "Café", "Coffee", 1)), 409, api.IdempotencyConflict)
	expectProblem(t, workerRequest(handler, "GET", path, b, ""), 404, api.NotFound)
	if err := ledger.Close(); err != nil {
		t.Fatal(err)
	}
	handler = Handler(home, "", EventIntake(eventTestLedger(t, home), testTargetPolicy()))
	statusIs(t, workerRequest(handler, "GET", path, a, ""), 200)
	expectProblem(t, workerRequest(handler, "PUT", path, a, event), 403, api.Forbidden)
}

func TestConnectorEventValidationAndRoutes(t *testing.T) {
	home, snapshot := testRegistration(t)
	token := testCredential(snapshot, "worker-a", "acct-a", 1)
	saveSnapshot(t, home, snapshot)
	ledger := eventTestLedger(t, home)
	handler := Handler(home, "", EventIntake(ledger, testTargetPolicy()))
	announceEventWorker(t, handler, token)
	path := eventBase + "validated"
	input := messageEvent("group-a", "thread", "valid")
	for _, invalid := range []string{
		strings.Replace(input, "valid", `\ud83d`, 1),
		strings.Replace(input, "valid", `\udc00`, 1),
		strings.Replace(input, `"text":"valid"`, `"text":null`, 1),
		strings.Replace(input, `"text":"valid"`, `"text":"valid","text":"other"`, 1),
		strings.Replace(input, `"thread_id"`, `"Thread_Id"`, 1),
		strings.Replace(input, `"text":"valid"`, `"text":" \ufeff"`, 1),
	} {
		expectProblem(t, workerRequest(handler, "PUT", path, token, invalid), 400, api.InvalidInput)
	}
	expectProblem(t, workerRequest(handler, "PUT", path, token, input+strings.Repeat(" ", 4096)), 413, api.PayloadTooLarge)
	expectProblem(t, workerRequest(handler, "PUT", path, token, messageEvent("other-group", "thread", "valid")), 403, api.RouteNotAllowed)

	candidate := snapshot.Routes["synthetic-inbox"]
	snapshot.Routes["also-matches"] = candidate
	saveSnapshot(t, home, snapshot)
	expectProblem(t, workerRequest(handler, "PUT", path, token, input), 409, api.AmbiguousRoute)
	delete(snapshot.Routes, "also-matches")
	candidate.Session = "per_sender"
	snapshot.Routes["synthetic-inbox"] = candidate
	saveSnapshot(t, home, snapshot)
	expectProblem(t, workerRequest(handler, "PUT", path, token, input), 400, api.InvalidInput)

	candidate.Session, candidate.Agent = "per_origin", "companion-only"
	snapshot.Routes["synthetic-inbox"] = candidate
	saveSnapshot(t, home, snapshot)
	expectProblem(t, workerRequest(handler, "PUT", path, token, input), 403, api.RouteNotAllowed)
	candidate.Agent = "lead"
	snapshot.Routes["synthetic-inbox"] = candidate
	saveSnapshot(t, home, snapshot)
	policy := testTargetPolicy()
	policy.CheckSession = func(context.Context, string, string, string) (bool, error) { return false, nil }
	blocked := Handler(home, "", EventIntake(ledger, policy))
	announceEventWorker(t, blocked, token)
	expectProblem(t, workerRequest(blocked, "PUT", path, token, input), 403, api.RouteNotAllowed)
	expectProblem(t, workerRequest(handler, "GET", path, token, ""), 404, api.NotFound)
}

func TestConnectorEventIdentityScopes(t *testing.T) {
	event := decodedEvent{kind: api.MessageReceived, source: map[string]string{"conversation_id": "origin", "thread_id": "thread"}}
	binding := workBinding{Route: "inbox", Revision: 1}
	initial := event.sessionID("a", binding, false)
	for _, next := range []string{
		event.sessionID("b", binding, false),
		event.sessionID("a", workBinding{Route: "inbox", Revision: 2}, false),
	} {
		if initial == next {
			t.Fatal("session crossed a connection or route revision")
		}
	}
	event.source["thread_id"] = "other"
	if initial == event.sessionID("a", binding, false) {
		t.Fatal("two threads share a session")
	}
	event.source["sender_id"] = "first"
	sender := event.sessionID("a", binding, true)
	event.source["sender_id"] = "second"
	if sender == event.sessionID("a", binding, true) {
		t.Fatal("per-sender sessions were not isolated")
	}
}

type delayedEventBody struct {
	reader *strings.Reader
	start  chan struct{}
	resume chan struct{}
}

func (d *delayedEventBody) Read(out []byte) (int, error) {
	select {
	case <-d.start:
	default:
		close(d.start)
	}
	<-d.resume
	return d.reader.Read(out)
}

func TestConnectorEventRevocationWinsBeforeCommit(t *testing.T) {
	for _, revoke := range []bool{true, false} {
		name := "narrow manifest"
		if revoke {
			name = "revoke credential"
		}
		t.Run(name, func(t *testing.T) {
			home, snapshot := testRegistration(t)
			a := testCredential(snapshot, "worker-a", "acct-a", 1)
			b := testCredential(snapshot, "worker-b", "acct-a", 2)
			saveSnapshot(t, home, snapshot)
			handler := Handler(home, "", EventIntake(eventTestLedger(t, home), testTargetPolicy()))
			announceEventWorker(t, handler, a)
			body := &delayedEventBody{strings.NewReader(messageEvent("group-a", "thread", "valid")), make(chan struct{}), make(chan struct{})}
			path := eventBase + "raced"
			request := httptest.NewRequestWithContext(t.Context(), "PUT", path, body)
			request.Header.Set("Authorization", "Bearer "+a)
			request.Header.Set("Content-Type", "application/json")
			result := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { defer close(done); handler.ServeHTTP(result, request) }()
			<-body.start
			wantStatus, wantProblem := 403, api.Forbidden
			if revoke {
				delete(snapshot.Credentials, "worker-a")
				saveSnapshot(t, home, snapshot)
				statusIs(t, workerRequest(handler, "GET", selfPath, b, ""), 200)
				wantStatus, wantProblem = 401, api.Unauthenticated
			} else {
				statusIs(t, workerRequest(handler, "PUT", manifestPath, a, `{"protocol_version":1,"event_types":[],"job_kinds":[]}`), 200)
			}
			close(body.resume)
			<-done
			expectProblem(t, result, wantStatus, wantProblem)
			expectProblem(t, workerRequest(handler, "GET", path, b, ""), 404, api.NotFound)
		})
	}
}

type pausedLookupLedger struct {
	eventLedger
	start  chan struct{}
	resume chan struct{}
}

func (l pausedLookupLedger) lookup(ctx context.Context, key receiptKey) (eventReceipt, bool, error) {
	close(l.start)
	<-l.resume
	return l.eventLedger.lookup(ctx, key)
}

func TestConnectorEventLookupCannotObservePostRevocationReceipt(t *testing.T) {
	home, snapshot := testRegistration(t)
	a := testCredential(snapshot, "worker-a", "acct-a", 1)
	b := testCredential(snapshot, "worker-b", "acct-a", 2)
	saveSnapshot(t, home, snapshot)
	ledger := pausedLookupLedger{eventTestLedger(t, home), make(chan struct{}), make(chan struct{})}
	handler := Handler(home, "", Intake{ledger: ledger, policy: testTargetPolicy()})
	announceEventWorker(t, handler, b)
	path := eventBase + "late"
	looked := make(chan *httptest.ResponseRecorder, 1)
	go func() { looked <- workerRequest(handler, "GET", path, a, "") }()
	<-ledger.start
	delete(snapshot.Credentials, "worker-a")
	saveSnapshot(t, home, snapshot)
	submitted := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		submitted <- workerRequest(handler, "PUT", path, b, messageEvent("group-a", "t", "accepted later"))
	}()
	select {
	case response := <-submitted:
		close(ledger.resume)
		<-looked
		t.Fatalf("receipt committed while authorized lookup was paused: %d", response.Code)
	case <-time.After(100 * time.Millisecond):
		close(ledger.resume)
	}
	expectProblem(t, <-looked, 404, api.NotFound)
	statusIs(t, <-submitted, 202)
	expectProblem(t, workerRequest(handler, "GET", path, a, ""), 401, api.Unauthenticated)
}

func TestConnectorResourceEventUsesResourceRoute(t *testing.T) {
	home, snapshot := testRegistration(t)
	token := testCredential(snapshot, "worker-b", "acct-b", 2)
	snapshot.Routes["activities"] = route{
		Connection: "acct-b", Revision: 1, Enabled: true, Event: api.ResourceChanged, Agent: "lead",
		Match: map[string]string{"resource_kind": "activity"}, Session: "per_origin", Reply: "none",
	}
	saveSnapshot(t, home, snapshot)
	handler := Handler(home, "", EventIntake(eventTestLedger(t, home), testTargetPolicy()))
	announceEventWorker(t, handler, token)
	valid := `{"type":"resource.changed","source":{"scope_id":"profile"},"data":{"resource":{"id":"large-9007199254740993","kind":"activity"},"change":"updated"}}`
	statusIs(t, workerRequest(handler, "PUT", eventBase+"activity-1", token, valid), 202)
	expectProblem(t, workerRequest(handler, "PUT", eventBase+"activity-2", token, strings.Replace(valid, `"updated"`, `"archived"`, 1)), 400, api.InvalidInput)
	expectProblem(t, workerRequest(handler, "PUT", eventBase+"activity-3", token, strings.Replace(valid, `"activity"`, `"route"`, 1)), 403, api.RouteNotAllowed)
}
