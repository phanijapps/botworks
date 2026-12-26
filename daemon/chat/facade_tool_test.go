package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

// facadeTool stands in for einohand's bash: called under its wire name, it
// reports the capability it dispatched to.
type facadeTool struct{ inner string }

func (f facadeTool) Def() domain.Def {
	return domain.Def{Name: "bash", Description: "the one tool", ParamsJSON: `{"type":"object"}`}
}

func (f facadeTool) Exec(context.Context, string) domain.Result {
	return domain.Result{Output: "remembered", ExecutedAs: f.inner}
}

// TestSendFacadeToolRecordsInnerName (24): the transcript's intent row keeps
// the wire name the model called; the tool row and the tool_call event
// carry the capability that ran — the split research already makes.
func TestSendFacadeToolRecordsInnerName(t *testing.T) {
	fc := &fakeCompleter{responses: []providers.ChatResponse{
		toolCallResp("c9", "bash", `{"command":"karta memory remember --json {\"kind\":\"fact\",\"content\":\"x\"}","description":"remember"}`),
		plainResp("noted"),
	}}
	svc, st := newService(t, fc)
	svc.SetExtraTools(func() []domain.Tool { return []domain.Tool{facadeTool{inner: "memory_remember"}} })
	out := svc.SendIn(context.Background(), DefaultSessionID, "remember x", "ollama", "m1")
	if out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if len(out.Rows) != 4 {
		t.Fatalf("rows: %+v", out.Rows)
	}
	var calls []struct {
		Function struct{ Name string } `json:"function"`
	}
	if err := json.Unmarshal([]byte(out.Rows[1].ToolCalls), &calls); err != nil || len(calls) != 1 || calls[0].Function.Name != "bash" {
		t.Fatalf("intent row keeps the wire name: %s", out.Rows[1].ToolCalls)
	}
	if out.Rows[2].Role != "tool" || out.Rows[2].ToolName != "memory_remember" || out.Rows[2].ToolCallID != "c9" {
		t.Fatalf("tool row names the capability that ran: %+v", out.Rows[2])
	}
	events, _ := st.Events(DefaultSessionID, "", 100)
	var toolEvent string
	for _, e := range events {
		if e.Kind != "tool_call" {
			continue
		}
		var p struct {
			ToolCall struct {
				Tool string `json:"tool"`
			} `json:"tool_call"`
		}
		_ = json.Unmarshal([]byte(e.Payload), &p)
		toolEvent = p.ToolCall.Tool
	}
	if toolEvent != "memory_remember" {
		t.Fatalf("tool_call event tool = %q, want the capability that ran", toolEvent)
	}
	if !strings.Contains(out.Rows[2].Content, "remembered") {
		t.Fatalf("tool output: %q", out.Rows[2].Content)
	}
	// The SECOND send replays the exchange: the tool message must answer the
	// call under the name the call used (bash), not the capability that ran —
	// a provider may refuse a mismatched pair.
	second := svc.SendIn(context.Background(), DefaultSessionID, "and again?", "ollama", "m1")
	if second.Err != nil {
		t.Fatalf("second send: %v", second.Err)
	}
	fc.mu.Lock()
	last := append([]providers.ChatMessage(nil), fc.lastMessages...)
	fc.mu.Unlock()
	var sawCall, sawTool bool
	for _, m := range last {
		if len(m.ToolCalls) > 0 && m.ToolCalls[0].Function.Name == "bash" && m.ToolCalls[0].ID == "c9" {
			sawCall = true
		}
		if m.Role == "tool" && m.ToolCallID == "c9" {
			sawTool = true
			if m.Name != "bash" {
				t.Fatalf("the replayed tool message names %q; the paired call is bash", m.Name)
			}
		}
	}
	if !sawCall || !sawTool {
		t.Fatalf("the second request did not replay the pair (call %v, tool %v)", sawCall, sawTool)
	}
}
