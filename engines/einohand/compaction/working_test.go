package compaction

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
	core "zbot/engine/einohand/lib/compaction"
)

func TestWorkingAgentContext(t *testing.T) {
	body := strings.Repeat("x", 12000)
	msgs := []*schema.Message{schema.SystemMessage("instructions"), schema.UserMessage("constraint")}
	for _, name := range []string{"skill_load", "skill_read", "attachment_list", "shell", "shell", "shell", "shell", "shell", "shell", "shell", "shell"} {
		msgs = append(msgs, &schema.Message{Role: schema.Tool, ToolName: name, Content: body}, schema.AssistantMessage("read", nil))
	}
	msgs = append(msgs, &schema.Message{Role: schema.Tool, Content: body})
	defs := []*schema.ToolInfo{{Name: "tool", Desc: "definition"}}
	before := core.EstimateTokens(RequestBytes(msgs, defs))
	old := append([]*schema.Message(nil), msgs...)
	pol := core.WithWorkingTarget(core.One{}, core.AgentWorkingTokens)
	stats, _ := Clear(pol, 128000, msgs, defs)
	if stats == nil || stats.TokensBefore != before || stats.TokensAfter != core.EstimateTokens(RequestBytes(msgs, defs)) {
		t.Fatal(stats)
	}
	if !reflect.DeepEqual(old[:8], msgs[:8]) || msgs[len(msgs)-1].Content != body || old[8].Content != body {
		t.Fatal("protected evidence or past request changed")
	}
	if err := Check(pol, "model", 1000, msgs, defs); err == nil {
		t.Fatal("hard guard refused nothing")
	}
	if err := Check(pol, "model", 0, msgs, defs); err != nil {
		t.Fatal(err)
	}
	short := []*schema.Message{schema.UserMessage("short")}
	want := *short[0]
	if stats, _ := Clear(pol, 128000, short, defs); stats != nil || !reflect.DeepEqual(&want, short[0]) {
		t.Fatal("short request changed")
	}
}
