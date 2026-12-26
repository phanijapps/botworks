package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type testAuthority struct{ paused bool }

func (*testAuthority) Available(string, int64) bool            { return true }
func (*testAuthority) ModelAllowed(string, int64, string) bool { return true }
func (*testAuthority) Acquire(ctx context.Context, _ string, _ int64, _ string) (context.Context, string, func(), error) {
	return ctx, "test-access", func() {}, nil
}
func (a *testAuthority) PauseQuota(string, int64)                        { a.paused = true }
func (*testAuthority) PublishCatalog(_ string, _ int64, fn func()) error { fn(); return nil }

type responseRoundTrip func(*http.Request) (*http.Response, error)

func (f responseRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func mockResponse(body string, ct string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(body))}
}
func event(raw string) string { return "data: " + raw + "\n\n" }
func TestChatGPTSummaryIsHistoricalData(t *testing.T) {
	body, err := responseBody(Provider{}, "model", []ChatMessage{{Role: "summary", Content: "old decision"}, {Role: "user", Content: "correction"}}, nil, "")
	if err != nil || !strings.Contains(string(body), `"role":"assistant"`) || strings.Contains(string(body), `"role":"developer"`) {
		t.Fatal(string(body), err)
	}
}

func TestChatGPTResponsesRequestAndToolReplay(t *testing.T) {
	p := NewAccountProvider("chatgpt", "acct-test", 1, &testAuthority{})
	var tool ChatToolDef
	tool.Type = "function"
	tool.Function.Name = "bash"
	tool.Function.Parameters = map[string]string{"type": "object"}
	first := event(`{"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","id":"rs_1","encrypted_content":"opaque","summary":[]},{"type":"function_call","id":"fc_1","call_id":"call_1","name":"bash","namespace":"local","arguments":"{\"command\":\"echo test\"}","status":"completed"}],"usage":{"input_tokens":20,"output_tokens":5}}}`)
	out, err := walkResponses(t.Context(), p, "gpt-test", strings.NewReader(first), []ChatToolDef{tool}, nil)
	if err != nil || len(out.Message.ToolCalls) != 1 || out.Message.ToolCalls[0].ID != "call_1" || out.Message.Replay == nil {
		t.Fatal("terminal tool call failed", err)
	}
	messages := []ChatMessage{{Role: "system", Content: "instructions"}, {Role: "user", Content: "hello"}, out.Message, {Role: "tool", ToolCallID: "call_1", Content: "test"}}
	c := NewChatClient()
	c.AccountHTTP = &http.Client{Transport: responseRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != accountOrigin+"/responses" || r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("wrong destination")
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		var body map[string]any
		if json.Unmarshal(raw, &body) != nil {
			t.Error("invalid request")
		}
		if body["store"] != false || body["stream"] != true || body["previous_response_id"] != nil || !strings.Contains(string(raw), `"role":"developer"`) || !strings.Contains(string(raw), `"encrypted_content":"opaque"`) || !strings.Contains(string(raw), `"call_id":"call_1","output":"test"`) {
			t.Error("missing stateless replay")
		}
		return mockResponse(event(`{"type":"response.output_text.delta","delta":"done"}`)+event(`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","id":"msg_1","status":"completed","content":[{"type":"output_text","text":"done"}]}],"usage":{"input_tokens":30,"output_tokens":1}}}`), "text/event-stream"), nil
	})}
	var text string
	final, err := c.ChatCompletionStream(t.Context(), p, "gpt-test", "", messages, nil, func(d ChatStreamDelta) { text += d.Text })
	if err != nil || text != "done" || final.Message.Content != "done" || final.Usage.PromptTokens != 30 {
		t.Fatal("invalid response", err)
	}
	switched, err := responseBody(p, "gpt-other", messages, nil, "")
	if err != nil || strings.Contains(string(switched), "opaque") {
		t.Fatal("opaque reasoning crossed model boundary")
	}
	if raw, _ := json.Marshal(out.Message); strings.Contains(string(raw), "opaque") {
		t.Fatal("private replay exposed")
	}
}
func TestChatGPTResponseFailureAndQuota(t *testing.T) {
	authority := &testAuthority{}
	p := NewAccountProvider("chatgpt", "id", 1, authority)
	for _, raw := range []string{
		event(`{"type":"response.output_text.delta","delta":"partial"}`),
		event(`{"type":"response.completed","response":{"output":[{"type":"message","id":"msg","content":[{"type":"output_text","text":"hi"}]}]}}`),
		event(`{"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","id":"fc","call_id":"call_1","name":"bash","arguments":"{}"}]}}`),
		event(`{"type":"response.failed","response":{"error":{"code":"subscription_sharing_usage_limit_exceeded"}}}`),
	} {
		if _, err := walkResponses(t.Context(), p, "model", strings.NewReader(raw), nil, nil); err == nil {
			t.Fatal("invalid terminal response accepted")
		}
	}
	if !authority.paused {
		t.Fatal("quota failure did not fence account")
	}
}
func TestChatGPTCatalogVisibilityAndBinding(t *testing.T) {
	p := NewAccountProvider("chatgpt", "id", 1, &testAuthority{})
	c := NewClient()
	c.AccountHTTP = &http.Client{Transport: responseRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != accountOrigin+"/models" || r.Header.Get("Authorization") != "Bearer test-access" {
			return nil, errors.New("wrong request")
		}
		return mockResponse(`{"models":[{"slug":"visible","display_name":"Visible model","visibility":"list"},{"slug":"hidden","visibility":"hidden"}]}`, "application/json"), nil
	})}
	models, err := c.ListModels(t.Context(), p, "")
	if err != nil || len(models) != 1 || models[0].DisplayName != "Visible model" || models[0].ProviderFingerprint != Fingerprint(p) {
		t.Fatal("invalid account catalog", err)
	}
}

func TestChatGPTStreamWithoutContentType(t *testing.T) {
	p := NewAccountProvider("chatgpt", "acct-test", 1, &testAuthority{})
	stream := event(`{"type":"response.output_text.delta","delta":"ok"}`) + event(`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","id":"msg","status":"completed","content":[{"type":"output_text","text":"ok"}]}]}}`)
	for _, header := range []string{"", "text/plain", "application/octet-stream", "Text/Event-Stream; charset=utf-8"} {
		t.Run(header, func(t *testing.T) {
			client := NewChatClient()
			client.AccountHTTP = &http.Client{Transport: responseRoundTrip(func(*http.Request) (*http.Response, error) {
				response := mockResponse(stream, header)
				if header == "" {
					response.Header.Del("Content-Type")
				}
				return response, nil
			})}
			result, err := client.ChatCompletion(t.Context(), p, "model", "", []ChatMessage{{Role: "user", Content: "test"}}, nil)
			if err != nil || result.Message.Content != "ok" {
				t.Fatal("valid stream rejected", err)
			}
		})
	}
	for _, tc := range []struct{ body, header string }{
		{`{"status":"completed","output":[]}`, "application/json"},
		{`{"status":"completed","output":[]}`, ""},
		{event(`{"type":"response.output_text.delta","delta":"partial"}`), ""},
	} {
		client := NewChatClient()
		client.AccountHTTP = &http.Client{Transport: responseRoundTrip(func(*http.Request) (*http.Response, error) { return mockResponse(tc.body, tc.header), nil })}
		if _, err := client.ChatCompletion(t.Context(), p, "model", "", []ChatMessage{{Role: "user", Content: "test"}}, nil); err == nil {
			t.Fatal("nonterminal response accepted")
		}
	}
}
