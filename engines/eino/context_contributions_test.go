package eino

import (
	"strings"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

func TestContextContributionsMeasureProtectedBatchAndSchemas(t *testing.T) {
	state := &adk.ChatModelAgentState{
		Messages: []*schema.Message{
			schema.SystemMessage("constraint: cite sources"),
			schema.UserMessage("original task"),
			schema.AssistantMessage(strings.Repeat("old notes ", 200), nil),
			schema.AssistantMessage("previous observation", nil),
			schema.AssistantMessage("", []schema.ToolCall{{ID: "one"}, {ID: "two"}}),
			schema.ToolMessage(strings.Repeat("source one ", 50), "one"),
			schema.ToolMessage(strings.Repeat("source two ", 50), "two"),
		},
		ToolInfos: []*schema.ToolInfo{{Name: "source", Desc: strings.Repeat("schema ", 80)}},
	}
	total, err := composedEstimate(state)
	if err != nil {
		t.Fatal(err)
	}
	fixed, protected, err := contextContributions(state, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fixed <= 32 || protected <= fixed || protected >= total {
		t.Fatalf("unexpected overlap: total=%d fixed=%d protected=%d", total, fixed, protected)
	}
	t.Logf("total=%d est fixed=%d est protected=%d est (overlapping)", total, fixed, protected)
}
