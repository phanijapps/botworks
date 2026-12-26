package einohand

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"

	"github.com/cloudwego/eino/components/model"
)

type responseAuthority struct{}

func (responseAuthority) Available(string, int64) bool { return true }
func (responseAuthority) Acquire(ctx context.Context, _ string, _ int64, _ string) (context.Context, string, func(), error) {
	return ctx, "test-access", func() {}, nil
}
func (responseAuthority) PauseQuota(string, int64)                          {}
func (responseAuthority) ModelAllowed(string, int64, string) bool           { return true }
func (responseAuthority) PublishCatalog(_ string, _ int64, fn func()) error { fn(); return nil }

type responseProvider struct{ p providers.Provider }

func (r responseProvider) ResolvedLookup(context.Context, string) (providers.Provider, string, error) {
	return r.p, "", nil
}

type einoResponseTransport func(*http.Request) (*http.Response, error)

func (f einoResponseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestAccountAnswerPreview(t *testing.T) {
	h := newHarness(t)
	p := providers.NewAccountProvider("chatgpt", "acct-test", 1, responseAuthority{})
	client := providers.NewChatClient()
	client.AccountHTTP = &http.Client{Transport: einoResponseTransport(func(r *http.Request) (*http.Response, error) {
		const events = `data: {"type":"response.reasoning_summary_text.delta","delta":"private"}

data: {"type":"response.output_text.delta","delta":"Visible"}

data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","id":"msg_1","status":"completed","content":[{"type":"output_text","text":"Visible answer"}]}]}}

`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(events))}, nil
	})}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	sub := h.bus.Subscribe(ctx, "session")
	in := driveInput{chatFree: &responsesModel{provider: p, modelID: "gpt-test", client: client}}
	rc := runScope{sessionID: "session", execID: "exec-root-session", goalMessageID: "goal"}
	for _, staged := range []bool{false, true} {
		reply, err := h.start().finalAnswer(ctx, in, rc, nil, 0, staged)
		if err != nil || reply.Content != "Visible answer" || replayOf(reply) == "" {
			t.Fatalf("failed to retain completed response: %+v %v", reply, err)
		}
		if staged {
			select {
			case ev := <-sub.Events():
				t.Fatalf("unexpected preview for staged output: %+v", ev)
			default:
			}
			continue
		}
		select {
		case ev := <-sub.Events():
			if ev.AgentAnswer == nil || ev.AgentAnswer.Content != "Visible" {
				t.Fatalf("unexpected preview: %+v", ev)
			}
		case <-ctx.Done():
			t.Fatal("missing preview")
		}
	}
}

func TestResponsesModelEngineToolRound(t *testing.T) {
	h := newHarness(t)
	p := providers.NewAccountProvider("chatgpt", "acct-test", 1, responseAuthority{})
	client := providers.NewChatClient()
	calls := 0
	client.AccountHTTP = &http.Client{Transport: einoResponseTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		if r.URL.String() != "https://api.openai.com/v1/responses" || r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("wrong account request")
		}
		var raw string
		if calls == 1 {
			if !strings.Contains(string(body), `"name":"bash"`) {
				t.Error("missing bash tool")
			}
			raw = `{"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","id":"rs_1","encrypted_content":"private-reasoning","summary":[]},{"type":"function_call","id":"fc_1","call_id":"call_1","name":"bash","namespace":"local","arguments":"{\"command\":\"karta help\",\"description\":\"Read capabilities\"}","status":"completed"}]}}`
		} else {
			if !strings.Contains(string(body), "private-reasoning") || !strings.Contains(string(body), `"type":"function_call_output"`) {
				t.Error("missing replay or tool result")
			}
			raw = `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","id":"msg_1","status":"completed","content":[{"type":"output_text","text":"Tool completed"}]}]}}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: " + raw + "\n\n"))}, nil
	})}
	e := New(Deps{Providers: responseProvider{p}, Store: h.st, Bus: h.bus, Tools: fakeProvider{}, NewModel: func(_ context.Context, prov providers.Provider, _ string, modelID string) (model.ToolCallingChatModel, error) {
		return &responsesModel{provider: prov, modelID: modelID, client: client}, nil
	}})
	stream, err := e.RunGoal(t.Context(), domain.GoalRequest{SessionID: "s-responses", Goal: "Use the tool", Model: "chatgpt/gpt-test"})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, stream)
	if calls != 2 || len(events) == 0 || events[len(events)-1].Text != "run completed" {
		t.Fatal("account engine run failed")
	}
	rows, err := h.st.Replay("s-responses", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if strings.Contains(r.ResponseReplay, "private-reasoning") {
			found = true
		}
	}
	if !found {
		t.Fatal("engine replay not persisted")
	}
}
