package einohand

import (
	"context"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"

	"github.com/cloudwego/eino/schema"
)

// Earlier reasoning crosses a user turn where the model's maker takes it
// back, and is said and left out where it does not — Freehand's continuity
// and Freehand's note.

func assistantRows(reasoning ...string) []store.Message {
	rows := []store.Message{{Role: "user", Content: "first goal"}}
	for _, r := range reasoning {
		rows = append(rows, store.Message{Role: "assistant", Content: "a reply", Reasoning: r, ToolCalls: `[{"id":"c","type":"function","function":{"name":"bash","arguments":"{}"}}]`},
			store.Message{Role: "tool", Content: "out", ToolCallID: "c", ToolName: "bash"})
	}
	return rows
}

func TestHistoryKeepsReasoningWhereTheMakerTakesIt(t *testing.T) {
	rows := assistantRows("THINK_ONE", "THINK_TWO")
	kept := historyMessages(rows, true)
	stripped := historyMessages(rows, false)
	var keptN, strippedN int
	for i, m := range kept {
		if m.Role == schema.Assistant {
			if m.ReasoningContent == "" || m.ReasoningContent != rows[i].Reasoning {
				t.Fatalf("kept history loses a reply's reasoning at %d: %q", i, m.ReasoningContent)
			}
			keptN++
		}
	}
	for _, m := range stripped {
		if m.ReasoningContent != "" {
			t.Fatalf("a maker that does not take it back must not receive it: %q", m.ReasoningContent)
		}
		if m.Role == schema.Assistant {
			strippedN++
		}
	}
	if keptN != 2 || strippedN != 2 || kept[1].ToolCalls == nil {
		t.Fatalf("two replies on both sides, tool calls intact: kept %d stripped %d", keptN, strippedN)
	}
}

func TestRequestMessagesStripReasoningForOtherMakers(t *testing.T) {
	live := []*schema.Message{
		schema.UserMessage("go"),
		{Role: schema.Assistant, Content: "", ReasoningContent: "THINK", ToolCalls: []schema.ToolCall{{ID: "c", Type: "function", Function: schema.FunctionCall{Name: "bash", Arguments: "{}"}}}},
		{Role: schema.Tool, Content: "out", ToolCallID: "c", ToolName: "bash"},
	}
	if got := requestMessages(live, true); got[1] != live[1] {
		t.Fatal("a maker that takes it back gets the live conversation itself")
	}
	got := requestMessages(live, false)
	if got[1].ReasoningContent != "" || len(got[1].ToolCalls) != 1 {
		t.Fatalf("stripped on the wire, tool calls intact: %+v", got[1])
	}
	if live[1].ReasoningContent != "THINK" {
		t.Fatal("the live conversation keeps its own (the copy is the request's)")
	}
}

// Two user turns on one session: the second turn's request carries the first
// turn's thinking for zai/glm-5.3; for a provider off the list it carries
// none, and the timeline says so.
func TestSecondTurnCarriesReasoningForwardOrSaysIt(t *testing.T) {
	for _, c := range []struct {
		name    string
		prov    *providers.Provider
		carried bool
	}{
		{"zai takes it back", &providers.Provider{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/paas/v4"}, true},
		{"a generic server does not", &providers.Provider{Name: "fake", Type: "openai-compatible", BaseURL: "http://127.0.0.1:1"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t,
				scriptStep{reasoning: "FIRST_TURN_THINKING", text: "first answer"},
				scriptStep{reasoning: "SECOND_TURN_THINKING", text: "second answer"})
			h.providers.prov = c.prov
			h.start()
			drain := func(goal string) []domain.TimelineEvent {
				ch, err := h.run(context.Background(), goal)
				if err != nil {
					t.Fatal(err)
				}
				var out []domain.TimelineEvent
				deadline := time.After(20 * time.Second)
				for open := true; open; {
					select {
					case ev, ok := <-ch:
						out, open = append(out, ev), ok
					case <-deadline:
						t.Fatal("the run did not finish")
					}
				}
				return out
			}
			drain("first goal")
			events := drain("second goal")
			// The second run's one request: the first turn's reply is history.
			h.model.mu.Lock()
			requests := len(h.model.requests)
			var history *schema.Message
			for _, m := range h.model.requests[requests-1] {
				if m.Role == schema.Assistant && m.Content == "first answer" {
					history = m
				}
			}
			h.model.mu.Unlock()
			if history == nil {
				t.Fatal("the first turn's reply is in the second turn's request")
			}
			var noted bool
			for _, ev := range events {
				if ev.Kind == domain.EventAgentStep && strings.Contains(ev.Text, "earlier reasoning not carried over") {
					noted = true
				}
			}
			if c.carried && (history.ReasoningContent != "FIRST_TURN_THINKING" || noted) {
				t.Fatalf("carried, and nothing to say: %q noted=%v", history.ReasoningContent, noted)
			}
			if !c.carried && (history.ReasoningContent != "" || !noted) {
				t.Fatalf("left out, and said: %q noted=%v", history.ReasoningContent, noted)
			}
			// Either way the rows keep both turns' thinking.
			rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
			kept := 0
			for _, r := range rows {
				if r.Role == "assistant" && r.Reasoning != "" {
					kept++
				}
			}
			if kept != 2 {
				t.Fatalf("both turns' reasoning is stored (%d)", kept)
			}
		})
	}
}

// The usage split is kept when the provider reports it, absent when not.
func TestReasoningTokensAreKept(t *testing.T) {
	h := newHarness(t,
		scriptStep{reasoning: "3,000 tokens of this", reasoningTokens: 3000, text: "the answer"},
	)
	h.start()
	ch, err := h.run(context.Background(), "how much was thinking")
	if err != nil {
		t.Fatal(err)
	}
	for range ch {
	}
	rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
	var found, absent int
	for _, r := range rows {
		if r.Role != "assistant" {
			continue
		}
		if r.ReasoningTokens.Valid && r.ReasoningTokens.Int64 == 3000 {
			found++
		} else if !r.ReasoningTokens.Valid {
			absent++
		}
	}
	if found != 1 || absent != 0 {
		t.Fatalf("the answer's reasoning tokens are kept (found %d, absent %d): %+v", found, absent, rows)
	}
}
