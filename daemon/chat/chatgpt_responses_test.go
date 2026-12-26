package chat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/providers"
)

type chatAccount struct{}

func (chatAccount) Available(string, int64) bool { return true }
func (chatAccount) Acquire(ctx context.Context, _ string, _ int64, _ string) (context.Context, string, func(), error) {
	return ctx, "test-token", func() {}, nil
}
func (chatAccount) PauseQuota(string, int64)                          {}
func (chatAccount) ModelAllowed(string, int64, string) bool           { return true }
func (chatAccount) PublishCatalog(_ string, _ int64, fn func()) error { fn(); return nil }

type chatTransport func(*http.Request) (*http.Response, error)

func (f chatTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestChatGPTQuickChatToolReplay(t *testing.T) {
	client := providers.NewChatClient()
	calls := 0
	client.AccountHTTP = &http.Client{Transport: chatTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		if r.URL.String() != "https://api.openai.com/v1/responses" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("wrong request")
		}
		if !strings.Contains(string(body), `"reasoning":{"effort":"low"}`) {
			t.Error("requested effort missing")
		}
		var raw string
		var deltas string
		if calls == 1 {
			raw = `{"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","id":"rs_test","encrypted_content":"opaque-reasoning","summary":[]},{"type":"function_call","id":"fc_test","call_id":"call_test","name":"clock.now","namespace":"local","arguments":"{}","status":"completed"}]}}`
		} else {
			if !strings.Contains(string(body), "opaque-reasoning") || !strings.Contains(string(body), `"type":"function_call_output"`) {
				t.Error("tool result or private replay missing")
			}
			deltas = "data: " + `{"type":"response.output_text.delta","delta":"Time checked"}` + "\n\n"
			raw = `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","id":"msg_test","status":"completed","content":[{"type":"output_text","text":"Time checked"}]}]}}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(deltas + "data: " + raw + "\n\n"))}, nil
	})}
	svc, store := newService(t, client)
	svc.provider = func(string) (providers.Provider, error) {
		return providers.NewAccountProvider("chatgpt", "acct-test", 1, chatAccount{}), nil
	}
	var text strings.Builder
	p, err := svc.provider("chatgpt")
	if err != nil {
		t.Fatal(err)
	}
	ctx := providers.WithReasoningEffort(t.Context(), p, "gpt-test", "low")
	out := svc.SendStreamIn(ctx, DefaultSessionID, "What time is it?", "chatgpt", "gpt-test", func(delta Delta) {
		if delta.Kind == "content" {
			text.WriteString(delta.Text)
		}
	})
	if out.Err != nil || len(out.Rows) != 4 || out.Rows[3].Content != "Time checked" || calls != 2 || text.String() != "Time checked" {
		t.Fatal("account chat failed", out.Err)
	}
	rows, err := store.Replay(DefaultSessionID, 0, 10)
	if err != nil || len(rows) != 4 || !strings.Contains(rows[1].ResponseReplay, "opaque-reasoning") {
		t.Fatal("private replay persistence failed", err)
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), "opaque-reasoning") {
		t.Fatal("private replay exposed in JSON")
	}
}
