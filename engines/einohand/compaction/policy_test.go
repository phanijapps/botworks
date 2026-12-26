package compaction

import (
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	shardcomp "zbot/engine/einohand/lib/compaction"
)

func TestClearAndCheck(t *testing.T) {
	big := strings.Repeat("x", 900)
	msgs := []*schema.Message{
		schema.UserMessage("go"),
		{Role: schema.Assistant, Content: "step 1"},
		{Role: schema.Tool, Content: big, ToolCallID: "c1", ToolName: "shell"},
		{Role: schema.Assistant, Content: "step 2"},
		{Role: schema.Tool, Content: big, ToolCallID: "c2", ToolName: "shell"},
		{Role: schema.Assistant, Content: "step 3"},
		{Role: schema.Tool, Content: big, ToolCallID: "c3", ToolName: "shell"},
		{Role: schema.Assistant, Content: "step 4"},
		{Role: schema.Tool, Content: big, ToolCallID: "c4", ToolName: "shell"},
		{Role: schema.Assistant, Content: "step 5"},
		{Role: schema.Tool, Content: big, ToolCallID: "c5", ToolName: "shell"},
		{Role: schema.Assistant, Content: "step 6"},
	}
	stats, text := Clear(shardcomp.One{}, 1500, msgs, nil)
	if stats == nil || stats.Strategy != "clear" || !strings.Contains(text, "cleared") {
		t.Fatalf("expected clearing: stats=%+v text=%q", stats, text)
	}
	if !strings.HasPrefix(msgs[2].Content, ClearedPrefix) {
		t.Fatalf("oldest tool result should be stubbed: %q", msgs[2].Content)
	}
	if err := Check(ResolvePolicy("none", shardcomp.One{}), "m", 1, msgs, nil); err != nil {
		t.Fatalf("none policy must allow: %v", err)
	}
	if err := Check(ResolvePolicy("input-guard", shardcomp.One{}), "m", 1, msgs, nil); err == nil {
		t.Fatal("input-guard policy must reject oversized request")
	}
}
