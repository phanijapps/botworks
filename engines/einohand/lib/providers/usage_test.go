package providers

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// S0 — the cached input a provider reports, in every spelling, with its
// presence kept; and the Responses serialization of requests laid out as S0
// sends them. Each test fails on its plant.

func TestTurnFailedResponseUsage(t *testing.T) {
	body := strings.NewReader("data: " + `{"type":"response.incomplete","response":{"usage":{"input_tokens":54,"output_tokens":3}}}` + "\n\n")
	result, err := walkResponses(t.Context(), Provider{}, "fixture", body, nil, nil)
	if err == nil || result.Usage.PromptTokens != 54 || result.Usage.CompletionTokens != 3 || result.Message.Content != "" {
		t.Fatal(result, err)
	}
}

func TestTurnUsagePresence(t *testing.T) {
	var u ChatUsage
	if err := json.Unmarshal([]byte(`{"prompt_tokens":0,"prompt_cache_hit_tokens":0}`), &u); err != nil {
		t.Fatal(err)
	}
	got := u.ObservedUsage()
	if got.Input.Reports != 1 || got.Input.Value != 0 || got.Output.Reports != 0 || got.Cached.Reports != 1 || got.Cached.Value != 0 {
		t.Fatal(got)
	}
}

func TestChatUsageReadsCachedTokens(t *testing.T) {
	decode := func(s string) ChatUsage {
		var u ChatUsage
		if err := json.Unmarshal([]byte(s), &u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	cases := []struct {
		name, body string
		cached     int64
		reported   bool
	}{
		{"the OpenAI and Z.ai spelling", `{"prompt_tokens":10,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":8}}`, 8, true},
		{"the DeepSeek spelling", `{"prompt_tokens":10,"completion_tokens":2,"prompt_cache_hit_tokens":5,"prompt_cache_miss_tokens":5}`, 5, true},
		{"the Responses spelling", `{"prompt_tokens":10,"completion_tokens":2,"input_tokens_details":{"cached_tokens":3}}`, 3, true},
		{"two spellings: the first present wins", `{"prompt_tokens":10,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":8},"prompt_cache_hit_tokens":5}`, 8, true},
		{"a reported zero is a report", `{"prompt_tokens":10,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":0}}`, 0, true},
		{"nothing reported", `{"prompt_tokens":10,"completion_tokens":2}`, 0, false},
		{"an empty details object reports nothing", `{"prompt_tokens":10,"completion_tokens":2,"prompt_tokens_details":{}}`, 0, false},
	}
	for _, c := range cases {
		u := decode(c.body)
		if u.PromptTokens != 10 || u.CompletionTokens != 2 || u.CachedTokens != c.cached || u.CachedTokensReported != c.reported {
			t.Fatalf("%s: got %+v, want cached=%d reported=%v", c.name, u, c.cached, c.reported)
		}
	}

	// the stream: a usage-only chunk carries it, the last usage chunk wins
	srv := sseServer(t, 200, []string{
		`{"choices":[{"delta":{"content":"Hel"}}],"usage":{"prompt_tokens":9,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":0}}}`,
		`{"choices":[{"delta":{"content":"lo"}}]}`,
		`{"choices":[],"usage":{"prompt_tokens":11,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":10}}}`,
		`[DONE]`,
	}, "")
	res, err := NewChatClient().ChatCompletionStream(t.Context(), Provider{Name: "p", BaseURL: srv.URL}, "m", "",
		[]ChatMessage{{Role: "user", Content: "hi"}}, nil, func(ChatStreamDelta) {})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if !res.Usage.CachedTokensReported || res.Usage.CachedTokens != 10 || res.Usage.PromptTokens != 11 {
		t.Fatalf("the stream's usage carries the cached input, the last usage chunk winning: %+v", res.Usage)
	}

	// the Responses terminal usage
	forty := int64(40)
	fifty, five := int64(50), int64(5)
	res, err = completedResponse(Provider{Name: "chatgpt"}, "gpt", responseTerminal{Status: "completed", Output: []json.RawMessage{
		json.RawMessage(`{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"ok"}]}`),
	}, Usage: struct {
		Input        *int64 `json:"input_tokens"`
		Output       *int64 `json:"output_tokens"`
		InputDetails *struct {
			CachedTokens *int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	}{Input: &fifty, Output: &five, InputDetails: &struct {
		CachedTokens *int64 `json:"cached_tokens"`
	}{CachedTokens: &forty}}}, nil)
	if err != nil {
		t.Fatalf("responses: %v", err)
	}
	if !res.Usage.CachedTokensReported || res.Usage.CachedTokens != 40 || res.Usage.PromptTokens != 50 {
		t.Fatalf("the Responses terminal usage carries the cached input: %+v", res.Usage)
	}
	res, err = completedResponse(Provider{Name: "chatgpt"}, "gpt", responseTerminal{Status: "completed", Output: []json.RawMessage{
		json.RawMessage(`{"id":"msg_2","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"ok"}]}`),
	}}, nil)
	if err != nil || res.Usage.CachedTokensReported {
		t.Fatalf("a terminal usage without the details reports nothing: %+v %v", res.Usage, err)
	}
}

// TestChatUsageAddKeepsPresence: an exchange's total sums the rounds that
// reported and is reported if any did.
func TestChatUsageAddKeepsPresence(t *testing.T) {
	var total ChatUsage
	total.Add(ChatUsage{PromptTokens: 100, CachedTokens: 800, CachedTokensReported: true})
	total.Add(ChatUsage{PromptTokens: 120, CachedTokens: 0, CachedTokensReported: true})
	total.Add(ChatUsage{PromptTokens: 140})
	if total.PromptTokens != 360 || total.CachedTokens != 800 || !total.CachedTokensReported {
		t.Fatalf("800, a reported zero, and a silent round: %+v", total)
	}
	var silent ChatUsage
	silent.Add(ChatUsage{PromptTokens: 10})
	silent.Add(ChatUsage{PromptTokens: 10, CachedTokens: 0, CachedTokensReported: false})
	if silent.CachedTokensReported || silent.CachedTokens != 0 {
		t.Fatalf("no round reported: the total is not reported: %+v", silent)
	}
}

// TestResponsesRequestsShareAPrefix (S0, T9): requests laid out as S0 sends
// them serialize to Responses input items that extend one another exactly —
// a tool round begins with the whole of the round before it — and the next
// send's items equal the previous request's up to the previous user item.
func TestResponsesRequestsShareAPrefix(t *testing.T) {
	p := Provider{Name: "chatgpt"}
	items := func(messages []ChatMessage) []json.RawMessage {
		body, err := responseBody(p, "gpt", messages, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		var req struct {
			Input []json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatal(err)
		}
		return req.Input
	}
	system := ChatMessage{Role: "system", Content: "<role>Karta.</role>"}
	turn := ChatMessage{Role: "user", Content: "<context>\n- a fact\n</context>\n\nfirst"}
	round1 := []ChatMessage{system, turn}
	call := ChatMessage{Role: "assistant", ToolCalls: []ChatToolCall{{ID: "c1", Type: "function"}}}
	call.ToolCalls[0].Function.Name = "clock.now"
	round2 := append(append([]ChatMessage{}, round1...), call, ChatMessage{Role: "tool", Content: "noon", ToolCallID: "c1"})
	a, b := items(round1), items(round2)
	if !reflect.DeepEqual(a, items(round1)) || !reflect.DeepEqual(b, items(round2)) {
		t.Fatal("the same messages serialize to the same items, a tool call's wire id included")
	}
	if !reflect.DeepEqual(b[:len(a)], a) || len(b) != len(a)+2 {
		t.Fatalf("a tool round begins with the whole of the round before it:\n%+v\n%+v", a, b)
	}
	// the next send: the earlier turn comes back from storage without its recall,
	// and the exchange's call and result are the same items they were
	next := []ChatMessage{system, {Role: "user", Content: "first"}, call, {Role: "tool", Content: "noon", ToolCallID: "c1"},
		{Role: "assistant", Content: "one"}, {Role: "user", Content: "<context>\n- another\n</context>\n\nagain"}}
	c := items(next)
	if !reflect.DeepEqual(c[0], a[0]) {
		t.Fatalf("the system item is shared:\n%s\n%s", a[0], c[0])
	}
	if reflect.DeepEqual(c[1], a[1]) {
		t.Fatalf("the previous turn went out with its recall and comes back without it — the items differ there:\n%s\n%s", a[1], c[1])
	}
	if !reflect.DeepEqual(c[2:4], b[2:4]) {
		t.Fatalf("the previous exchange's call and result are the same items on the next send:\n%s\n%s", c[2:4], b[2:4])
	}
}
