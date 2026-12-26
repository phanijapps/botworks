package einohand

import (
	"context"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
)

// The model's thinking is kept. An agent run stores the reasoning of every
// assistant row — the intent row and the answer — as Quick Chat always did;
// the engine dropped it at the seam before, so "what was in the tokens" had
// no answer once the step was over. The staged answer after a card carries
// it too (surface.go).
func TestAgentRunKeepsTheModelsReasoning(t *testing.T) {
	h := newHarness(t,
		scriptStep{reasoning: "Look before answering: what can I offer?", calls: []schema.ToolCall{{ID: "r1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta help`)}}}},
		scriptStep{reasoning: "The help is in; answer plainly.", text: "here is what I can do"})
	h.start()
	ch, err := h.run(context.Background(), "what can you do")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(20 * time.Second)
	for done := false; !done; {
		select {
		case _, open := <-ch:
			done = !open
		case <-deadline:
			t.Fatal("the run did not finish")
		}
	}
	rows, err := h.st.Replay("s-"+t.Name(), 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var intents, answers int
	for _, r := range rows {
		switch {
		case r.Role == "assistant" && r.ToolCalls != "":
			intents++
			if r.Reasoning != "Look before answering: what can I offer?" {
				t.Fatalf("the intent row keeps the step's reasoning: %q", r.Reasoning)
			}
		case r.Role == "assistant" && r.Content == "here is what I can do":
			answers++
			if r.Reasoning != "The help is in; answer plainly." {
				t.Fatalf("the answer row keeps its reasoning: %q", r.Reasoning)
			}
		}
	}
	if intents != 1 || answers != 1 {
		t.Fatalf("one intent, one answer: %d %d (%+v)", intents, answers, rows)
	}
	// A step without thinking stores none — never a stale copy of the step before.
	for _, r := range rows {
		if r.Role == "tool" && r.Reasoning != "" {
			t.Fatalf("a tool row carries no reasoning: %+v", r)
		}
	}
}
