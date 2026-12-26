package eino

import (
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestCompletedBatchIdentityRequiresOriginalIntent(t *testing.T) {
	t.Parallel()
	ids := newMessageIDs()
	intent := &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "reused", Function: schema.FunctionCall{Name: "delegate_researcher"}}}}
	ids.beginBatch(intent)
	ids.recordResult("reused", "new-row")
	result := &schema.Message{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "reused"}
	clone := *intent
	ids.bindCompletedBatch([]*schema.Message{&clone, result})
	if ids.replayRowID(result) != "" {
		t.Fatal("cloned intent bound a live result")
	}
	ids.bindCompletedBatch([]*schema.Message{intent, result})
	if ids.replayRowID(result) != "new-row" {
		t.Fatal("original completed batch was not bound")
	}
}

func TestCompletedBatchIdentityRejectsDuplicateResult(t *testing.T) {
	t.Parallel()
	ids := newMessageIDs()
	intent := &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "call", Function: schema.FunctionCall{Name: "delegate_researcher"}}}}
	ids.beginBatch(intent)
	ids.recordResult("call", "first")
	ids.recordResult("call", "second")
	result := &schema.Message{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call"}
	ids.bindCompletedBatch([]*schema.Message{intent, result})
	if ids.replayRowID(result) != "" {
		t.Fatal("ambiguous result was bound")
	}
}
