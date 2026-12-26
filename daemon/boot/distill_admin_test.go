package boot

import (
	"context"
	"testing"

	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/shard/memory/alaya"
	"zbot/shard/memory/distiller"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

type noSessions struct{}

func (noSessions) FinishedSessions(context.Context, int, func(string) bool) ([]distiller.Session, error) {
	return nil, nil
}

type neverLLM struct{}

func (neverLLM) Complete(context.Context, string, string, string, string) (string, error) {
	return "", context.Canceled
}

type fixedSettings struct{}

func (fixedSettings) Read(context.Context) (distiller.Settings, error) {
	return distiller.Settings{Provider: "ollama", Model: "x"}, nil
}

// A4: the admin composes alaya's markers, the worker and the store —
// the tally with reasons and session_gone, a re-queue that refuses what
// it must, one event, and a wake-up within its floor.
func TestDistillAdminStatusAndRequeue(t *testing.T) {
	db, err := zbotstore.Open(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, id := range []string{"dead", "retry", "ok"} { // "gone" has no row: a cleared conversation
		if _, err := db.EnsureSession(id, "chat"); err != nil {
			t.Fatal(err)
		}
	}
	bus := eventbus.New()
	sys, err := alaya.OpenInMemory(bus)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = sys.MarkDistillationFailure(ctx, "dead", 3, true, "parse: observations: invalid character", "")
	_ = sys.MarkDistillationFailure(ctx, "gone", 3, true, "llm: timeout", "")
	_ = sys.MarkDistillationFailure(ctx, "retry", 1, false, "parse: $: not json", "")
	_ = sys.MarkDistilled(ctx, "ok", 0, false)
	_ = sys.MarkDistillationFailure(ctx, "dream:user", 2, false, "12 records · 3 sessions", "") // the dream's daily-cap bookkeeping, as DreamDue writes it
	worker := distiller.New(sys, noSessions{}, neverLLM{}, fixedSettings{}, nil)
	admin := distillAdmin{alaya: sys, worker: worker, db: db}

	h, err := admin.DistillationStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if h.OK != 1 || h.Dead != 2 || h.Retry != 1 {
		t.Fatalf("the tally: %+v", h)
	}
	if h.LastPass != nil {
		t.Fatal("no pass has run: last_pass is absent")
	}
	gone := map[string]bool{}
	for _, d := range h.DeadSessions {
		gone[d.SessionID] = d.SessionGone
		if d.Reason == "" || d.Attempts != 3 {
			t.Fatalf("each dead letter carries why: %+v", d)
		}
	}
	if !gone["gone"] || gone["dead"] {
		t.Fatalf("session_gone follows the store: %v", gone)
	}

	sub := bus.Subscribe(ctx, domain.OperatorTopic)
	res, err := admin.RetryDistillation(ctx, nil, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Requeued != 1 || !res.Kicked || len(res.Refused) != 1 || res.Refused[0].Code != "session_gone" || res.Refused[0].SessionID != "gone" {
		t.Fatalf("all: the recoverable one is re-queued, the gone one refused: %+v", res)
	}
	select {
	case ev := <-sub.Events():
		if p := ev.AlayaToolInvoked; p == nil || p.Tool != "distillation_retry" || len(p.AffectedIDs) != 1 || p.AffectedIDs[0] != "dead" {
			t.Fatalf("one event with the re-queued id: %+v", p)
		}
	default:
		t.Fatal("the re-queue emits one event")
	}
	markers, _ := sys.DistillationMarkers(ctx)
	if _, still := markers["dead"]; still {
		t.Fatal("the dead marker is cleared")
	}
	if _, still := markers["gone"]; !still {
		t.Fatal("the gone session's marker is left alone")
	}
	// Named refusals: a success is terminal, an unknown session is unknown;
	// a retrying session with a transcript IS re-queued; the second wake-up
	// within the floor is absorbed.
	res, err = admin.RetryDistillation(ctx, []string{"ok", "nope", "retry"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Requeued != 1 || res.Kicked || len(res.Refused) != 2 || res.Refused[0].Code != "already_distilled" || res.Refused[1].Code != "unknown_session" {
		t.Fatalf("named: %+v", res)
	}
	markers, _ = sys.DistillationMarkers(ctx)
	if _, still := markers["retry"]; still {
		t.Fatal("the retrying session's marker is cleared too")
	}
	h, _ = admin.DistillationStatus(ctx)
	if h.Retry != 0 || h.Dead != 1 {
		t.Fatalf("the tally after: %+v", h)
	}
	// dismiss_gone: the gone session's marker is cleared — nothing to retry, and it would sit
	// on the health surface forever — every other marker is untouched, one event names it,
	// the worker is not woken; a second call finds nothing.
	sub = bus.Subscribe(ctx, domain.OperatorTopic)
	if res, err = admin.RetryDistillation(ctx, nil, false, true); err != nil || res.Dismissed != 1 || res.Requeued != 0 || res.Kicked || len(res.Refused) != 0 {
		t.Fatalf("dismiss_gone: %+v %v", res, err)
	}
	select {
	case ev := <-sub.Events():
		if p := ev.AlayaToolInvoked; p == nil || p.Tool != "distillation_dismiss_gone" || len(p.AffectedIDs) != 1 || p.AffectedIDs[0] != "gone" {
			t.Fatalf("one event with the dismissed id: %+v", p)
		}
	default:
		t.Fatal("the dismissal emits one event")
	}
	markers, _ = sys.DistillationMarkers(ctx)
	if _, still := markers["gone"]; still {
		t.Fatal("the gone session's marker is cleared")
	}
	for _, kept := range []string{"ok", "dream:user"} {
		if _, still := markers[kept]; !still {
			t.Fatalf("the %s marker is untouched", kept)
		}
	}
	h, _ = admin.DistillationStatus(ctx)
	if h.Dead != 0 {
		t.Fatalf("nothing dead-lettered is left: %+v", h)
	}
	if res, err = admin.RetryDistillation(ctx, nil, false, true); err != nil || res.Dismissed != 0 {
		t.Fatalf("nothing to dismiss the second time: %+v %v", res, err)
	}
}
