//go:build unix

package connectorworker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	api "zbot/daemon/server/apigen/worker"
)

func TestConnectorDispatchFIFOAndIndependentSessions(t *testing.T) {
	home, snap := testRegistration(t)
	token := testCredential(snap, "worker", "acct-a", 1)
	saveSnapshot(t, home, snap)
	ledger := eventTestLedger(t, home)
	intake := EventIntake(ledger, testTargetPolicy())
	handler := Handler(home, "", intake)
	announceEventWorker(t, handler, token)
	for _, item := range []struct{ id, thread string }{{"first", "same"}, {"second", "same"}, {"other", "separate"}} {
		statusIs(t, workerRequest(handler, "PUT", eventBase+item.id, token, messageEvent("group-a", item.thread, item.id)), 202)
	}
	svc := &service{intake: intake, read: (&authority{home: home}).read}
	entered, independent := make(chan struct{}), make(chan struct{})
	var calls []string
	var mu sync.Mutex
	var firstBusy = true
	admit := func(ctx context.Context, work DispatchGoal, hooks DispatchHooks) (DispatchResult, error) {
		mu.Lock()
		calls = append(calls, work.Text)
		mu.Unlock()
		switch work.Text {
		case "first":
			if firstBusy {
				close(entered)
				select {
				case <-independent:
					return DispatchResult{}, nil // busy otherwise stays at the head
				case <-ctx.Done():
					return DispatchResult{}, ctx.Err()
				}
			}
		case "other":
			select {
			case <-entered:
				close(independent)
			case <-ctx.Done():
				return DispatchResult{}, ctx.Err()
			}
		}
		return DispatchResult{Run: "run-" + work.Text, Status: "completed"}, hooks.Authorized(func() error { return nil })
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := svc.dispatchPass(ctx, ledger, admit); err != nil {
		t.Fatal(err)
	}
	for id, expected := range map[string]string{"first": "queued", "second": "queued", "other": "completed"} {
		assertDispatchReceipt(t, handler, token, id, expected)
	}
	firstBusy = false
	if err := svc.dispatchPass(ctx, ledger, admit); err != nil {
		t.Fatal(err)
	}
	assertDispatchReceipt(t, handler, token, "first", "completed")
	if err := svc.dispatchPass(ctx, ledger, admit); err != nil {
		t.Fatal(err)
	}
	assertDispatchReceipt(t, handler, token, "second", "completed")
	if calls[len(calls)-2] != "first" || calls[len(calls)-1] != "second" {
		t.Fatalf("same-session order: %v", calls)
	}
}

func TestConnectorDispatchRechecksPinnedRouteAfterRestart(t *testing.T) {
	home, snap := testRegistration(t)
	token := testCredential(snap, "worker", "acct-a", 1)
	saveSnapshot(t, home, snap)
	ledger := eventTestLedger(t, home)
	intake := EventIntake(ledger, testTargetPolicy())
	handler := Handler(home, "", intake)
	announceEventWorker(t, handler, token)
	statusIs(t, workerRequest(handler, "PUT", eventBase+"before-edit", token, messageEvent("group-a", "same", "pinned")), 202)
	if err := ledger.Close(); err != nil {
		t.Fatal(err)
	}
	route := snap.Routes["synthetic-inbox"]
	route.Revision++
	snap.Routes["synthetic-inbox"] = route
	saveSnapshot(t, home, snap)
	ledger = eventTestLedger(t, home)
	admit := func(_ context.Context, work DispatchGoal, hooks DispatchHooks) (DispatchResult, error) {
		if work.Agent != "lead" || work.Ward != "test-ward" || work.Text != "pinned" || work.ProvisionedSession != "" {
			t.Errorf("work lost its pinned assignment across restart: %+v", work)
		}
		err := hooks.Authorized(func() error {
			t.Error("an edited route authorized the previous revision")
			return nil
		})
		if !errors.Is(err, ErrDispatchRevoked) {
			t.Errorf("authorization error: %v", err)
		}
		return DispatchResult{Status: "cancelled", Code: "route_revoked"}, nil
	}
	router, stop := Start(t.Context(), home, "", EventIntake(ledger, testTargetPolicy()), Dispatch{Admit: admit})
	defer stop()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		if result := readDispatchReceipt(t, router, token, "before-edit"); result.Status == "cancelled" {
			if result.RunId != nil || result.ErrorCode == nil || *result.ErrorCode != "route_revoked" {
				t.Fatalf("wrong cancellation: %+v", result)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("restart did not reconcile the queued receipt")
}

func TestConnectorDispatchReceiptReservationAndRetention(t *testing.T) {
	ledger := eventTestLedger(t, t.TempDir())
	ctx := t.Context()
	clock := time.Unix(100, 0)
	ledger.now = func() time.Time { return clock }
	key := receiptKey{"test", "event"}
	accept := func() {
		t.Helper()
		_, outcome, err := ledger.accept(ctx, key, []byte("data"), workLimits{3, 3, 1}, func() (workBinding, error) {
			return workBinding{Session: "session", Reply: true, Retention: 10}, nil
		})
		if err != nil || outcome != accepted {
			t.Fatalf("accept: %v %v", outcome, err)
		}
	}
	accept()
	pending, err := ledger.pending(ctx, 0, 3)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if err := ledger.provisioned(ctx, pending[0].id, "fixture-session-identity"); err != nil {
		t.Fatal(err)
	}
	if err := ledger.record(ctx, pending[0], DispatchResult{Run: "first-run", Status: "running"}); err != nil {
		t.Fatal(err)
	}
	pending, err = ledger.pending(ctx, 0, 3)
	if err != nil || len(pending) != 1 || pending[0].session != "fixture-session-identity" || pending[0].run != "first-run" {
		t.Fatalf("running: %+v %v", pending, err)
	}
	if err := ledger.record(ctx, pending[0], DispatchResult{Status: "cancelled", Code: "session_removed"}); err != nil {
		t.Fatal(err)
	}
	row, found, err := ledger.lookup(ctx, key)
	if err != nil || !found || row.Run != "first-run" || row.Code != "session_removed" {
		t.Fatalf("terminal receipt: %+v %v %v", row, found, err)
	}
	clock = clock.Add(10 * time.Second)
	if _, found, err := ledger.lookup(ctx, key); err != nil || found {
		t.Fatalf("settled receipt failed to expire: %v %v", found, err)
	}
	accept()
	newHeads, err := ledger.pending(ctx, 0, 3)
	if err != nil || len(newHeads) != 1 || newHeads[0].id == pending[0].id || newHeads[0].run != "" {
		t.Fatalf("fresh acceptance recovered an older run: %+v %v", newHeads, err)
	}
	if err := ledger.record(ctx, newHeads[0], DispatchResult{Run: "next-run", Status: "completed", ReplyEligible: true}); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Hour)
	row, found, err = ledger.lookup(ctx, key)
	if err != nil || !found || row.Run != "next-run" {
		t.Fatalf("outstanding reply reservation was lost: %+v %v %v", row, found, err)
	}
}

func assertDispatchReceipt(t *testing.T, router http.Handler, token, id, status string) {
	t.Helper()
	if rec := readDispatchReceipt(t, router, token, id); string(rec.Status) != status {
		t.Fatalf("event %s: status %s, want %s", id, rec.Status, status)
	}
}

func readDispatchReceipt(t *testing.T, router http.Handler, token, id string) api.ConnectorWorkerReceipt {
	t.Helper()
	response := workerRequest(router, "GET", eventBase+id, token, "")
	statusIs(t, response, 200)
	var receipt api.ConnectorWorkerReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestConnectorDispatchDoesNotWaitForUnrelatedPage(t *testing.T) {
	ledger := eventTestLedger(t, t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for n := range dispatchBatch + 1 {
		id := fmt.Sprint(n)
		_, outcome, err := ledger.accept(ctx, receiptKey{"fixture", id},
			[]byte(messageEvent("group-a", id, id)), workLimits{dispatchBatch + 1, 1, 0},
			func() (workBinding, error) { return workBinding{Session: "session-" + id}, nil })
		if err != nil || outcome != accepted {
			t.Fatalf("fixture accept %s: %v %v", id, outcome, err)
		}
	}
	last := make(chan struct{})
	svc := &service{}
	err := svc.dispatchPass(ctx, ledger, func(ctx context.Context, work DispatchGoal, _ DispatchHooks) (DispatchResult, error) {
		switch work.Text {
		case "0":
			select {
			case <-last:
			case <-ctx.Done():
				return DispatchResult{}, ctx.Err()
			}
		case fmt.Sprint(dispatchBatch):
			close(last)
		}
		return DispatchResult{Status: "completed", Run: "run-" + work.Text}, nil
	})
	if err != nil {
		t.Fatalf("an unrelated admission blocked the next page: %v", err)
	}
}

func TestConnectorDispatchRetiresEvidenceAfterTerminalCommit(t *testing.T) {
	home := t.TempDir()
	ledger := eventTestLedger(t, home)
	expiryClock := func() time.Time { return time.Unix(100, 0) }
	ledger.now = expiryClock
	ctx := t.Context()
	key := receiptKey{"local", "receipt"}
	if _, _, err := ledger.accept(ctx, key, []byte("data"), workLimits{1, 1, 0}, func() (workBinding, error) {
		return workBinding{Session: "session", Retention: 1}, nil
	}); err != nil {
		t.Fatal(err)
	}
	heads, err := ledger.pending(ctx, 0, 1)
	if err != nil || len(heads) != 1 {
		t.Fatalf("pending: %+v %v", heads, err)
	}
	if err := ledger.record(ctx, heads[0], DispatchResult{Run: "run", Status: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatal(err)
	}
	ledger = eventTestLedger(t, home)
	ledger.now = expiryClock
	fail := errors.New("conversation store unavailable")
	if err := acknowledgeAdmissions(ctx, ledger, func(context.Context, string, string) error { return fail }); !errors.Is(err, fail) {
		t.Fatalf("expected failed evidence retirement: %v", err)
	}
	var retired int
	for range 2 {
		if err := acknowledgeAdmissions(ctx, ledger, func(_ context.Context, session, submission string) error {
			if session != "session" || submission != submissionID(heads[0].id) {
				t.Errorf("retired the wrong evidence: %s %s", session, submission)
			}
			retired++
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if retired != 1 {
		t.Fatalf("expected exactly one successful retirement, got %d", retired)
	}
	rec, found, err := ledger.lookup(ctx, key)
	if err != nil || !found || rec.Run != "run" || rec.Status != "interrupted" {
		t.Fatalf("retirement changed the terminal receipt: %+v %v %v", rec, found, err)
	}
}
