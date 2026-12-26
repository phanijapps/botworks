package alaya

import (
	"context"
	"errors"
	"strings"
	"testing"

	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

func TestDistillationMarkersRoundTrip(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if err := s.MarkDistilled(ctx, "sess-1", 3, true); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkDistilled(ctx, "sess-2", 1, false); err != nil {
		t.Fatal(err)
	}
	markers, err := s.DistillationMarkers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(markers) != 2 {
		t.Fatalf("want 2 markers, got %d", len(markers))
	}
	if m := markers["sess-1"]; !m.DeadLetter || m.Attempts != 3 {
		t.Fatalf("sess-1 marker wrong: %+v", m)
	}
	if m := markers["sess-2"]; m.DeadLetter || m.Attempts != 1 {
		t.Fatalf("sess-2 marker wrong: %+v", m)
	}
}

// A3: a failed attempt's marker says why; the success marker that
// replaces it inside the transaction carries no reason.
func TestDistillationFailureMarkerCarriesReason(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	long := strings.Repeat("x", domain.DistillationReasonMax+40)
	if err := s.MarkDistillationFailure(ctx, "sess-f", 1, false, "parse: observations: is a string, not an array", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkDistillationFailure(ctx, "sess-d", 3, true, long, string(domain.ErrConflict)); err != nil {
		t.Fatal(err)
	}
	markers, err := s.DistillationMarkers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if m := markers["sess-f"]; !strings.Contains(m.Reason, "parse:") || m.ErrorCode != "" {
		t.Fatalf("the retryable failure names its reason: %+v", m)
	}
	if m := markers["sess-d"]; !m.DeadLetter || len(m.Reason) != domain.DistillationReasonMax || m.ErrorCode != string(domain.ErrConflict) {
		t.Fatalf("the dead letter names its reason, bounded, with the code: %+v", m)
	}
	// The success marker (the transaction's MarkDistilledLocked) replaces the failure.
	if err := s.MarkDistilled(ctx, "sess-f", 0, false); err != nil {
		t.Fatal(err)
	}
	markers, _ = s.DistillationMarkers(ctx)
	if m := markers["sess-f"]; m.Attempts != 0 || m.DeadLetter || m.Reason != "" || m.ErrorCode != "" {
		t.Fatalf("success clears the reason: %+v", m)
	}
}

func TestSeamEventsDistillerOnly(t *testing.T) {
	// Distiller-source seam write emits exactly one event; agent-source
	// seam write emits none (Dispatch owns that path).
	bus := eventbus.New()
	s := &System{store: newFakeDriver(), bus: bus}
	ctx := context.Background()
	distillerHost := domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: "s-d"}
	agentHostCtx := domain.AlayaHostContext{Source: domain.SourceAgent, SessionID: "s-a"}

	subD := bus.Subscribe(ctx, "s-d")
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "from distiller"}}, distillerHost); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-subD.Events():
		if ev.AlayaToolInvoked == nil || ev.AlayaToolInvoked.Tool != ToolRemember {
			t.Fatalf("wrong event: %+v", ev)
		}
		if ev.AlayaToolInvoked.Provenance == nil || ev.AlayaToolInvoked.Provenance.Source != domain.SourceDistiller {
			t.Fatalf("provenance must be distiller: %+v", ev.AlayaToolInvoked.Provenance)
		}
	default:
		t.Fatal("distiller seam write must emit one event")
	}
	select {
	case ev := <-subD.Events():
		t.Fatalf("exactly one event expected, got second: %+v", ev)
	default:
	}

	subA := bus.Subscribe(ctx, "s-a")
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "from agent"}}, agentHostCtx); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-subA.Events():
		t.Fatalf("agent-source seam write must NOT emit (Dispatch owns it): %+v", ev)
	default:
	}
}

// Concurrent close during dispatch/recall: the snapshot-under-mutex fix
// (final-gate P1) must not data-race or nil-panic.
func TestConcurrentCloseDuringUse(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	host := domain.AlayaHostContext{Source: domain.SourceAgent}
	// Seed.
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "race probe"}}, host); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 50; i++ {
			_, _ = s.Recall(ctx, domain.RecallRequest{Query: "race"}, domain.AlayaHostContext{})
			_, _ = s.About(ctx, domain.ExploreRequest{Target: "user"})
		}
	}()
	_ = s.Close() // concurrent with readers
	<-done
	// Post-close reads degrade cleanly.
	if _, err := s.Recall(ctx, domain.RecallRequest{Query: "x"}, domain.AlayaHostContext{}); err == nil {
		t.Fatal("recall after close must degrade")
	}
}

// A4: the re-queue clears a failed marker, refuses a success (terminal)
// and an unknown session, and the operator action reaches the Timeline.
func TestRequeueDistillation(t *testing.T) {
	bus := eventbus.New()
	s := &System{store: newFakeDriver(), bus: bus}
	ctx := context.Background()
	_ = s.MarkDistillationFailure(ctx, "dead", 3, true, "parse: $: not json", "")
	_ = s.MarkDistillationFailure(ctx, "retry", 1, false, "llm: timeout", "")
	_ = s.MarkDistilled(ctx, "ok", 0, false)

	if err := s.RequeueDistillation(ctx, "ok"); !errors.Is(err, ErrAlreadyDistilled) {
		t.Fatalf("a success is terminal: %v", err)
	}
	var ae *domain.AlayaError
	if err := s.RequeueDistillation(ctx, "nope"); !errors.As(err, &ae) || ae.Code != domain.ErrNotFound {
		t.Fatalf("an unknown session is a not-found refusal: %v", err)
	}
	for _, id := range []string{"dead", "retry"} {
		if err := s.RequeueDistillation(ctx, id); err != nil {
			t.Fatalf("requeue %s: %v", id, err)
		}
	}
	markers, _ := s.DistillationMarkers(ctx)
	if _, still := markers["dead"]; still {
		t.Fatal("the dead marker is gone")
	}
	if _, still := markers["retry"]; still {
		t.Fatal("the retry marker is gone")
	}
	if m, ok := markers["ok"]; !ok || m.Attempts != 0 {
		t.Fatal("the success marker is untouched")
	}
	sub := bus.Subscribe(ctx, OperatorTopic) // the operator event carries no session — the "" topic
	s.EmitOperator(ctx, "distillation_retry", []string{"dead", "retry"})
	var ev domain.TimelineEvent
	select {
	case ev = <-sub.Events():
	default:
		t.Fatal("one operator event expected")
	}
	p := ev.AlayaToolInvoked
	if p == nil || p.Tool != "distillation_retry" || p.Outcome != "success" {
		t.Fatalf("one operator event, by tool name: %+v", p)
	}
	if len(p.AffectedIDs) != 2 || p.AffectedIDs[0] != "dead" || p.Provenance == nil || p.Provenance.AgentID != "operator" {
		t.Fatalf("the event carries the re-queued ids and the operator provenance: %+v", p)
	}
	select {
	case ev := <-sub.Events():
		t.Fatalf("exactly one event, got a second: %+v", ev)
	default:
	}
}
