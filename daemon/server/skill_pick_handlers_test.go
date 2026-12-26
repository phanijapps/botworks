package server

// S2a — a picked skill through the HTTP handlers. Each case fails on its
// plant (docs/architecture/design/skills-decision-model-s2.md).

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/providers"
	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/skills"
)

func postChat(t *testing.T, srv *httptest.Server, path, body, accept string) (int, string, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Content-Type"), string(raw)
}

func TestChatHandlersRefuseAPickedSkillBeforeAnything(t *testing.T) {
	db, err := zbotstore.Open(filepath.Join(t.TempDir(), "pick.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SetDefaultModel("p/before"); err != nil {
		t.Fatal(err)
	}
	svc := &scriptedStreamChat{
		deltas:  []chat.Delta{{Kind: "content", Text: "hi"}},
		outcome: chat.SendOutcome{Rows: []zbotstore.Message{{ID: "m1", Role: "assistant", Content: "hi"}}, EndCursor: 1},
	}
	exchangeRan, picksAsked := false, 0
	svc.onCall = func() { exchangeRan = true }
	refusing := func(reason string) {
		svc.preparePick = func(context.Context, string, string, string, string) (*skills.PreparedPick, error) {
			picksAsked++
			return nil, &chat.SkillRefusal{Reason: reason}
		}
	}
	srv := httptest.NewServer(New(nil, providers.NewClient(), nil, svc, nil, nil, db, nil, nil, nil, nil, "test").Routes())
	defer srv.Close()
	const pickSend = `{"text":"hi","model":"p/m","skill":"x"}`

	assertRefused := func(status int, contentType, body string) {
		t.Helper()
		var e struct{ Code, Message string }
		if status != http.StatusBadRequest || !strings.Contains(contentType, "application/json") || json.Unmarshal([]byte(body), &e) != nil || e.Code != "skill_refused" {
			t.Fatalf("a refused pick is a 400 skill_refused JSON, got %d %s %s", status, contentType, body)
		}
	}
	assertUntouched := func(where string) {
		t.Helper()
		if exchangeRan {
			t.Fatalf("%s: the exchange ran", where)
		}
		if model, _ := db.DefaultModel(); model != "p/before" {
			t.Fatalf("%s: the default model moved to %q", where, model)
		}
		if len(svc.pickOptions) != 0 {
			t.Fatalf("%s: options reached the exchange: %+v", where, svc.pickOptions)
		}
	}

	// the stream endpoint: refused before the headers are committed
	refusing(`skill_pick: "x" is a person-only skill; the model may not load it`)
	status, contentType, body := postChat(t, srv, "/api/chat/send", pickSend, "text/event-stream")
	assertRefused(status, contentType, body)
	if !strings.Contains(body, "person-only") {
		t.Fatalf("the reason is the message: %s", body)
	}
	assertUntouched("stream")
	// the sync endpoint
	status, contentType, body = postChat(t, srv, "/api/chat/messages", pickSend, "")
	assertRefused(status, contentType, body)
	assertUntouched("sync")
	// a pick with files: refused without asking the picker
	asked := picksAsked
	status, contentType, body = postChat(t, srv, "/api/chat/send", `{"text":"hi","model":"p/m","skill":"x","attachment_ids":["a"]}`, "text/event-stream")
	assertRefused(status, contentType, body)
	if !strings.Contains(body, "without files") || picksAsked != asked {
		t.Fatalf("a pick with files is refused before the picker: %s (asked %d → %d)", body, asked, picksAsked)
	}
	assertUntouched("files")
	// an unknown session is the handlers' 404, not a verdict
	status, _, body = postChat(t, srv, "/api/chat/send", `{"text":"hi","model":"p/m","skill":"x","session_id":"nope"}`, "text/event-stream")
	if status != http.StatusNotFound || !strings.Contains(body, "not_found") {
		t.Fatalf("an unknown session is 404, got %d %s", status, body)
	}
	// an agent command is refused: the service decides that; the fake stands in
	refusing("skill_pick: a picked skill rides a plain Quick Chat message")
	status, contentType, body = postChat(t, srv, "/api/chat/messages", `{"text":"$ researcher find it","model":"p/m","skill":"x"}`, "")
	assertRefused(status, contentType, body)
	if !strings.Contains(body, "plain Quick Chat message") {
		t.Fatalf("the routing refusal's reason: %s", body)
	}
	assertUntouched("agent command")

	// admitted: the stream opens and the option reaches the exchange
	svc.preparePick = func(context.Context, string, string, string, string) (*skills.PreparedPick, error) {
		return &skills.PreparedPick{Name: "x", Source: "user", Body: []byte("x")}, nil
	}
	status, contentType, _ = postChat(t, srv, "/api/chat/send", pickSend, "text/event-stream")
	if status != http.StatusOK || !strings.Contains(contentType, "text/event-stream") || !exchangeRan || len(svc.pickOptions) != 1 {
		t.Fatalf("an admitted pick opens the stream and reaches the exchange: %d %s ran=%v options=%d", status, contentType, exchangeRan, len(svc.pickOptions))
	}
	if model, _ := db.DefaultModel(); model != "p/m" {
		t.Fatalf("a committed exchange still records the default model: %q", model)
	}

	// the one refusal known only inside the exchange (the headroom): the
	// terminal frame carries it on the stream, the 400 on the sync endpoint
	refusedInside := &chat.SendOutcome{Err: &chat.SkillRefusal{Reason: `skill_pick: "x" is about 9000 tokens and the request would be about 9000 of the model's 8000`}}
	svc.outcome, svc.syncOutcome = *refusedInside, refusedInside
	status, contentType, body = postChat(t, srv, "/api/chat/send", pickSend, "text/event-stream")
	if status != http.StatusOK || !strings.HasPrefix(contentType, "text/event-stream") || !strings.Contains(body, `"skill_refused"`) || !strings.Contains(body, "of the model's 8000") || !strings.Contains(body, "chat_exchange") {
		t.Fatalf("the stream stays open and its terminal exchange carries the headroom refusal:\n%d %s %s", status, contentType, body)
	}
	status, contentType, body = postChat(t, srv, "/api/chat/messages", pickSend, "")
	assertRefused(status, contentType, body)
	if !strings.Contains(body, "of the model's 8000") {
		t.Fatalf("the sync endpoint's 400 carries the numbers: %s", body)
	}
	if len(svc.syncOptions) != 1 {
		t.Fatalf("the sync handler hands the prepared pick to the exchange: %d options", len(svc.syncOptions))
	}
}
