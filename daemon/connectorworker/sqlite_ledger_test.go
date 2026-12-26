//go:build unix

package connectorworker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestConnectorLedgerCapacityAndStorageFailure(t *testing.T) {
	ledger := eventTestLedger(t, t.TempDir())
	ctx := t.Context()
	limits := workLimits{pending: 3, session: 1, replies: 1}
	put := func(id, session string, reply bool, want intakeOutcome) {
		t.Helper()
		// Exercise the same interface without any provider or worker types.
		var store eventLedger = ledger
		_, outcome, err := store.accept(ctx, receiptKey{"local:test", id}, []byte("payload"), limits,
			func() (workBinding, error) { return workBinding{Session: session, Reply: reply}, nil })
		if err != nil || outcome != want {
			t.Fatalf("%s: outcome=%v err=%v, want %v", id, outcome, err, want)
		}
	}
	put("a", "thread-a", true, accepted)
	put("b", "thread-b", true, saturated)
	put("c", "thread-a", false, saturated)
	put("a", "thread-a", true, duplicate)
	put("b", "thread-b", false, accepted)
	if _, err := ledger.db.ExecContext(ctx, `CREATE TRIGGER refuse_one BEFORE INSERT ON connector_events
		WHEN NEW.event_id = 'fail' BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`); err != nil {
		t.Fatal(err)
	}
	failed := receiptKey{"local:test", "fail"}
	if _, _, err := ledger.accept(ctx, failed, []byte("payload"), limits,
		func() (workBinding, error) { return workBinding{Session: "thread-c"}, nil }); err == nil {
		t.Fatal("failed storage write appeared accepted")
	}
	if _, found, err := ledger.lookup(ctx, failed); found || err != nil {
		t.Fatalf("failed row persisted: %v %v", found, err)
	}
	put("d", "thread-c", false, accepted)
	put("e", "thread-d", false, saturated)
}

func TestConnectorLedgerConcurrentAcceptance(t *testing.T) {
	home := t.TempDir()
	first, second := eventTestLedger(t, home), eventTestLedger(t, home)
	ctx := t.Context()
	limits := workLimits{pending: 2, session: 2, replies: 2}
	resolver := func() (workBinding, error) { return workBinding{Session: "shared"}, nil }
	var wg sync.WaitGroup
	outcomes := make(chan intakeOutcome, 4)
	for _, attempt := range []struct {
		store   eventLedger
		id      string
		payload string
	}{
		{first, "one", "a"},
		{second, "one", "a"},
		{first, "two", "b"},
		{second, "three", "c"},
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, outcome, err := attempt.store.accept(ctx, receiptKey{"integration:a", attempt.id}, []byte(attempt.payload), limits, resolver)
			if err != nil {
				t.Errorf("accept: %v", err)
				return
			}
			outcomes <- outcome
		}()
	}
	wg.Wait()
	close(outcomes)
	count := make(map[intakeOutcome]int)
	for outcome := range outcomes {
		count[outcome]++
	}
	// Selectively verify that exactly one identity wins a later same-ID
	// conflict, even if the first ID was the one that hit capacity.
	if count[accepted] != 2 || count[duplicate]+count[saturated] != 2 {
		t.Fatalf("unexpected concurrent results: %v", count)
	}
	for _, id := range []string{"one", "two", "three"} {
		key := receiptKey{"integration:a", id}
		if _, exists, err := first.lookup(ctx, key); err != nil {
			t.Fatal(err)
		} else if exists {
			_, result, err := second.accept(ctx, key, []byte("changed"), limits, resolver)
			if err != nil || result != conflict {
				t.Fatalf("expected conflict for %s: %v %v", id, result, err)
			}
		}
	}

	// Race two different payloads under the same new identity. Exactly one
	// payload gets the receipt, across two independent store connections.
	outcomes = make(chan intakeOutcome, 2)
	for index, store := range []eventLedger{first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, result, err := store.accept(ctx, receiptKey{"integration:b", "same"}, []byte(fmt.Sprint(index)), limits, resolver)
			if err != nil {
				t.Errorf("accept conflicting values: %v", err)
				return
			}
			outcomes <- result
		}()
	}
	wg.Wait()
	close(outcomes)
	count = make(map[intakeOutcome]int)
	for outcome := range outcomes {
		count[outcome]++
	}
	if count[accepted] != 1 || count[conflict] != 1 {
		t.Fatalf("unexpected conflicting results: %v", count)
	}
}

func TestConnectorLedgerRetentionAndFreshAcceptanceIdentity(t *testing.T) {
	home := t.TempDir()
	ledger := eventTestLedger(t, home)
	ctx := t.Context()
	ledger.now = func() time.Time { return time.Unix(100, 0) }
	key := receiptKey{"integration:a", "reused"}
	accept := func(store eventLedger) string {
		t.Helper()
		_, result, err := store.accept(ctx, key, []byte("event"), workLimits{2, 2, 1},
			func() (workBinding, error) { return workBinding{Session: "session-a"}, nil })
		if err != nil || result != accepted {
			t.Fatalf("accept: %v %v", result, err)
		}
		var id string
		if err := ledger.db.QueryRowContext(ctx, `SELECT acceptance_id FROM connector_events WHERE scope=? AND event_id=?`,
			key.scope, key.event).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	before := accept(ledger)
	// Slice 2 rows have no expiry while queued. Simulate the terminal state
	// supplied by Slice 3 to exercise the retention rule independently.
	if _, err := ledger.db.ExecContext(ctx, `UPDATE connector_events SET expires_at = 10 WHERE event_id = 'reused'`); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := ledger.lookup(ctx, key); !exists || err != nil {
		t.Fatalf("unsettled event expired: %v %v", exists, err)
	}
	if _, err := ledger.db.ExecContext(ctx, `UPDATE connector_events SET status = 'completed' WHERE event_id = 'reused'`); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := ledger.lookup(ctx, key); exists || err != nil {
		t.Fatalf("terminal receipt survived expiry: %v %v", exists, err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatal(err)
	}
	ledger = eventTestLedger(t, home)
	if after := accept(ledger); after == before {
		t.Fatal("reacceptance reused the prior goal identity")
	}
}

func TestConnectorLedgerClosedStoreReturnsError(t *testing.T) {
	ledger := eventTestLedger(t, t.TempDir())
	if err := ledger.Close(); err != nil {
		t.Fatal(err)
	}
	_, _, err := ledger.accept(t.Context(), receiptKey{"scope", "event"}, []byte("work"), workLimits{1, 1, 1},
		func() (workBinding, error) { return workBinding{}, errors.New("unexpected resolver") })
	if err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("expected storage error: %v", err)
	}
}

func TestConnectorLedgerRejectsConflictingQueuedAssignment(t *testing.T) {
	ledger := eventTestLedger(t, t.TempDir())
	ctx := t.Context()
	limits := workLimits{pending: 3, session: 2, replies: 1}
	binding := workBinding{Session: "same-revision", Agent: "lead", Ward: "ward"}
	resolve := func() (workBinding, error) { return binding, nil }
	if _, result, err := ledger.accept(ctx, receiptKey{"integration:a", "first"}, []byte("input"), limits, resolve); err != nil || result != accepted {
		t.Fatalf("first acceptance: %v %v", result, err)
	}
	binding.Agent = "replacement"
	key := receiptKey{"integration:a", "second"}
	if _, _, err := ledger.accept(ctx, key, []byte("input"), limits, resolve); !errors.Is(err, errRouteNotAllowed) {
		t.Fatalf("same session accepted a conflicting lead: %v", err)
	}
	if _, found, err := ledger.lookup(ctx, key); found || err != nil {
		t.Fatalf("conflicting assignment left a receipt: %v %v", found, err)
	}
}
