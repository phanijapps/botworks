package eino

import (
	"errors"
	"strings"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestLocalOverflowIdentifiesFixedAndUnreclaimedPayload(t *testing.T) {
	for _, tc := range []struct {
		name      string
		messages  []*schema.Message
		opts      []model.Option
		component string
	}{
		{"tool schemas", []*schema.Message{schema.UserMessage("task")}, []model.Option{model.WithTools([]*schema.ToolInfo{{Name: "large", Desc: strings.Repeat("x", 1000)}})}, "fixed instructions and tool schemas"},
		{"protected messages", []*schema.Message{schema.UserMessage(strings.Repeat("x", 1000))}, nil, "no accepted reclaim candidate or protected context"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkModelRequest("fake/model", 80, tc.messages, tc.opts)
			var overflow *localContextOverflow
			if !errors.As(err, &overflow) || overflow.component != tc.component {
				t.Fatalf("expected %s, got %v", tc.component, err)
			}
		})
	}
}

func TestLocalOverflowSeventySevenTokensOverWithSchemas(t *testing.T) {
	msgs := []*schema.Message{schema.SystemMessage("system"), schema.UserMessage("question")}
	defs := []*schema.ToolInfo{{Name: "search", Desc: strings.Repeat("schema data ", 500)}}
	estimate, err := composedEstimate(&adk.ChatModelAgentState{Messages: msgs, ToolInfos: defs})
	if err != nil || estimate <= 77 {
		t.Fatalf("estimate %d: %v", estimate, err)
	}
	limit := estimate - 77
	u := usageModel{name: "fake/model", limit: limit}
	_, err = u.Generate(t.Context(), msgs, model.WithTools(defs))
	var overflow *localContextOverflow
	if !errors.As(err, &overflow) || overflow.component != "fixed instructions and tool schemas" {
		t.Fatalf("77-token overflow: %v", err)
	}
}
