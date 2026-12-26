package chat

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

type sensitiveTool struct{ stubTool }

func (s sensitiveTool) Exec(context.Context, string) domain.Result {
	return domain.Result{Output: "private-result", Err: errors.New("private-tool-error")}
}

func TestTurnObservationPreservesExchange(t *testing.T) {
	var requests [][]providers.ChatMessage
	var kinds, rows []string
	for _, enabled := range []bool{false, true} {
		call := toolCallResp("private-id", "shell", `{"command":"private-command"}`)
		call.Usage = providers.ChatUsage{PromptTokens: 50, CompletionTokens: 3, CachedTokensReported: true}
		answer := plainResp("private-response")
		answer.Usage = providers.ChatUsage{PromptTokens: 75, CompletionTokens: 4}
		fc := &fakeCompleter{responses: []providers.ChatResponse{call, answer}}
		svc, db := newService(t, fc)
		svc.toolProv = staticProvider{[]domain.Tool{sensitiveTool{stubTool{name: "shell"}}}}
		var reports []domain.TurnReport
		ctx := t.Context()
		if enabled {
			ctx = domain.WithTurnObserver(ctx, func(r domain.TurnReport) { reports = append(reports, r) })
		}
		out := svc.SendIn(ctx, DefaultSessionID, "private-prompt", "fixture", "model")
		if out.Err != nil || len(out.Rows) != 4 || !strings.Contains(out.Rows[2].Content, "private-tool-error") {
			t.Fatal(out)
		}
		events, err := db.Events(DefaultSessionID, "", 100)
		if err != nil {
			t.Fatal(err)
		}
		var gotKinds, gotRows []string
		for _, event := range events {
			gotKinds = append(gotKinds, event.Kind)
		}
		for _, row := range out.Rows {
			gotRows = append(gotRows, row.Role, row.Content, row.ToolCalls)
		}
		if !enabled {
			requests, kinds, rows = fc.allMessages, gotKinds, gotRows
			continue
		}
		if !reflect.DeepEqual(requests, fc.allMessages) || !reflect.DeepEqual(kinds, gotKinds) || !reflect.DeepEqual(rows, gotRows) {
			t.Fatal("observation changed the exchange")
		}
		if len(reports) != 1 {
			t.Fatal("expected one report")
		}
		r := reports[0]
		if r.Outcome != domain.Success || r.Rounds != 2 || r.Tools != 1 || r.Usage.Input.Value != 125 || r.Usage.Output.Value != 7 || r.Usage.Cached.Reports != 1 || r.Usage.Cached.Value != 0 || r.Phases[domain.FirstAnswer].Calls != 0 {
			t.Fatal(r)
		}
		data, err := json.Marshal(r)
		if err != nil || strings.Contains(string(data), "private-") {
			t.Fatal("sensitive observation")
		}
	}
}

func TestTurnJSONFallback(t *testing.T) {
	fc := &fakeStreamCompleter{scripts: [][]providers.ChatStreamDelta{{
		{Kind: providers.DeltaReasoning, Text: "think", Fallback: true},
		{Kind: providers.DeltaContent, Text: "complete", Fallback: true},
	}}}
	svc, _ := newService(t, fc)
	var r domain.TurnReport
	ctx := domain.WithTurnObserver(t.Context(), func(report domain.TurnReport) { r = report })
	var delivered string
	out := svc.SendStreamIn(ctx, DefaultSessionID, "question", "fixture", "model", func(d Delta) { delivered += d.Text })
	if out.Err != nil || delivered != "thinkcomplete" || r.Phases[domain.FirstAnswer].Calls != 0 || r.Phases[domain.FirstReasoning].Calls != 0 {
		t.Fatal(out, r)
	}
}

func TestTurnStreamingAndUnknownCounters(t *testing.T) {
	fc := &fakeStreamCompleter{scripts: [][]providers.ChatStreamDelta{{
		{Kind: providers.DeltaReasoning, Text: "think"},
		{Kind: providers.DeltaContent, Text: "one"},
		{Kind: providers.DeltaContent, Text: "two"},
	}}}
	svc, db := newService(t, fc)
	var r domain.TurnReport
	ctx := domain.WithTurnObserver(t.Context(), func(report domain.TurnReport) { r = report })
	out := svc.SendStreamIn(ctx, DefaultSessionID, "question", "fixture", "model", func(Delta) {})
	if out.Err != nil || len(out.Rows) != 2 || out.Rows[1].Content != "onetwo" || r.Phases[domain.FirstAnswer].Calls != 1 || r.Phases[domain.FirstReasoning].Calls != 1 || r.Usage != (domain.Usage{}) {
		t.Fatal(out, r)
	}
	rows, err := db.Replay(DefaultSessionID, 0, 10)
	if err != nil || len(rows) != 2 {
		t.Fatal("unexpected per-fragment persistence")
	}
}
