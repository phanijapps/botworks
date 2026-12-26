package intent

import (
	"context"
	"testing"

	"zbot/zh/domain"
)

// E2: the analyst asks for the model's declared max output as
// max_tokens — the context window is an input bound, not an output cap
// — and falls back to the window when nothing is declared. The safety
// valve keeps measuring against the window whatever is asked.
func TestAnalystAsksForTheOutputLimit(t *testing.T) {
	pkt := bigPacket(20)

	fc := &fakeCompleter{responses: []string{bareContract}}
	a := Analyzer{Completer: fc, Snapshot: noopSnap()}
	d, err := a.Analyze(context.Background(), "goal", pkt, "zai", "glm-5.3", Limits{ContextWindow: 1000000, OutputLimit: 131072, Source: domain.WindowCatalog})
	if err != nil {
		t.Fatal(err)
	}
	if fc.extraBodies[0]["max_tokens"] != 131072 {
		t.Fatalf("a declared output limit is the max_tokens asked for: %v", fc.extraBodies[0])
	}
	if d.Trimmed || len(d.Packet.Skills) != 20 {
		t.Fatalf("a 1M window does not trim: trimmed=%v", d.Trimmed)
	}

	fc = &fakeCompleter{responses: []string{bareContract}}
	a = Analyzer{Completer: fc, Snapshot: noopSnap()}
	if _, err := a.Analyze(context.Background(), "goal", pkt, "zai", "glm-5.3", Limits{ContextWindow: 128000, Source: domain.WindowFallback}); err != nil {
		t.Fatal(err)
	}
	if fc.extraBodies[0]["max_tokens"] != 128000 {
		t.Fatalf("with nothing declared the window is asked for, as before: %v", fc.extraBodies[0])
	}

	// The valve is about the window: a tiny window trims the packet even
	// while the request asks for a large declared output.
	fc = &fakeCompleter{responses: []string{bareContract}}
	a = Analyzer{Completer: fc, Snapshot: noopSnap()}
	tiny := Limits{ContextWindow: 9000, OutputLimit: 131072, Source: domain.WindowCatalog}
	if tiny.Budget() != 9000-OutputReserve {
		t.Fatalf("the budget derives from the window, not the output limit: %d", tiny.Budget())
	}
	d, err = a.Analyze(context.Background(), "goal", pkt, "zai", "glm-5.3", tiny)
	if err != nil {
		t.Fatalf("a 9k window must still trim and analyze (the valve measures against the window): %v", err)
	}
	if !d.Trimmed {
		t.Fatal("a tiny window must trim the packet although a large output is declared")
	}
	if fc.extraBodies[0]["max_tokens"] != 131072 {
		t.Fatalf("the declared output is still what is asked: %v", fc.extraBodies[0])
	}
}
