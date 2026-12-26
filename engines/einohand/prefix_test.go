package einohand

import (
	"encoding/json"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

func TestPrefixAgentRebinding(t *testing.T) {
	h := newHarness(t, scriptStep{text: "first"}, scriptStep{text: "second"}, scriptStep{text: "third"})
	h.agent = &registry.AgentSpec{Name: "analyst", Type: registry.AgentWard, Ward: "work", SystemPrompt: "Instruction A"}
	if err := h.st.CreateResearchSession("s-"+t.Name(), "fixture", h.agent.Name, "work"); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if i == 2 {
			h.agent.SystemPrompt = "Instruction B"
		}
		ch, err := h.run(t.Context(), "question")
		if err != nil {
			t.Fatal(err)
		}
		drain(t, ch)
	}
	req := h.model.requests
	if len(req) != 3 || req[0][0].Role != "system" || req[0][0].Content != req[1][0].Content || !strings.Contains(req[2][0].Content, "Instruction B") || strings.Contains(req[2][0].Content, "Instruction A") {
		t.Fatal("stale or unstable agent instructions")
	}
	defs := h.model.toolsOf()
	a, _ := json.Marshal(defs[0])
	b, _ := json.Marshal(defs[1])
	if len(defs[0]) == 0 || string(a) != string(b) || defs[0][0] == defs[1][0] {
		t.Fatal("bound definitions must be stable and run-local")
	}
}

func TestPrefixIndependentRuns(t *testing.T) {
	h := newHarness(t, scriptStep{text: "one"}, scriptStep{text: "two"})
	e := h.start()
	first, err := e.RunGoal(t.Context(), domain.GoalRequest{SessionID: "one", Model: "fake/m", Goal: "private one"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.RunGoal(t.Context(), domain.GoalRequest{SessionID: "two", Model: "fake/m", Goal: "private two"})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, first)
	drain(t, second)
	if len(h.model.requests) != 2 {
		t.Fatal("missing requests")
	}
	for _, req := range h.model.requests {
		raw, err := json.Marshal(req)
		if err != nil || strings.Contains(string(raw), "private one") == strings.Contains(string(raw), "private two") {
			t.Fatal("session leak")
		}
	}
}
