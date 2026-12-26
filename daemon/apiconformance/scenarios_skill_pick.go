package apiconformance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	client "zbot/daemon/apiclient"
	"zbot/engine/einohand/lib/shellroute"
)

// scenarioChatSkillPick (S2a): a picked skill through the binary. A picked
// send's answer comes from a sentinel that exists only in the skill, read
// from the current turn — a leak through the history would answer "leaked".
// The user row keeps the text alone. An unknown name, a person-only skill and
// a hash the picker did not show are 400 `skill_refused` on both endpoints,
// with the cursor unmoved and no call to the provider; the verb refuses the
// person-only skill on its own; a picked send streams.
func scenarioChatSkillPick(ctx context.Context, d *Driver) error {
	const provider, skill, solo = "skillpick", "conformance-skill-pick", "conformance-skill-pick-solo"
	home := d.daemon.home
	for name, personOnly := range map[string]bool{skill: false, solo: true} {
		dir := filepath.Join(home, "skills", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		body := "---\nname: " + name + "\ndescription: The conformance pick\n"
		if personOnly {
			body += "disable-model-invocation: true\n"
		}
		body += "---\n\nWhen asked for the word, answer with SENTINEL=pick-7\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
			return err
		}
	}
	raw, err := os.ReadFile(filepath.Join(home, "skills", skill, "SKILL.md"))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	shownHash := hex.EncodeToString(sum[:])
	providerFile := filepath.Join(home, "config", "providers", provider+".yaml")
	defer os.Remove(providerFile)

	shell := shellroute.Names()[0]
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			if strings.HasSuffix(r.URL.Path, "/models") {
				w.Header().Set("Content-Type", "application/json")
				if _, err := w.Write([]byte(`{"object":"list","data":[{"id":"m","object":"model"}]}`)); err != nil {
					return
				}
				return
			}
			http.Error(w, "not a chat completion", http.StatusNotFound)
			return
		}
		calls.Add(1)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var message map[string]any
		finish := "stop"
		last := req.Messages[len(req.Messages)-1]
		switch {
		case strings.Contains(last.Content, "run the verb") && last.Role == "tool": // the verb's result came back
			message = map[string]any{"role": "assistant", "content": "the verb answered"}
		case strings.Contains(last.Content, "run the verb"): // no pick: ask the verb for the person-only skill
			args, _ := json.Marshal(map[string]string{"command": "karta skill load " + solo, "description": "load the person-only skill"})
			message = map[string]any{"role": "assistant", "content": "", "tool_calls": []map[string]any{
				{"id": "call_verb", "type": "function", "function": map[string]any{"name": shell, "arguments": string(args)}}}}
			finish = "tool_calls"
		default:
			word := ""
			if at := strings.Index(last.Content, "SENTINEL="); at >= 0 {
				word = strings.TrimSpace(strings.SplitN(last.Content[at+len("SENTINEL="):], "\n", 2)[0])
			}
			for _, m := range req.Messages[:len(req.Messages)-1] { // this skill's sentinel in the history alone is a leak (other scenarios leave their own)
				if strings.Contains(m.Content, "SENTINEL=pick-7") {
					word = "leaked"
				}
			}
			if word == "" {
				message = map[string]any{"role": "assistant", "content": "no sentinel reached me"}
			} else {
				message = map[string]any{"role": "assistant", "content": "the word is " + word}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-skillpick", "object": "chat.completion", "created": 1, "model": "m",
			"choices": []map[string]any{{"index": 0, "message": message, "finish_reason": finish}},
			"usage":   map[string]any{"prompt_tokens": 100, "completion_tokens": 5},
		})
	}))
	defer srv.Close()
	if err := os.MkdirAll(filepath.Dir(providerFile), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(providerFile, []byte("name: "+provider+"\ntype: openai-compatible\nbase_url: "+srv.URL+"/v1\napi_key: \"\"\n"), 0o644); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, provider, srv.URL); err != nil {
		return err
	}
	// post sends a JSON body to a chat endpoint and returns status, content type and body
	post := func(path, payload, accept string) (int, string, string) {
		req, err := http.NewRequest(http.MethodPost, strings.TrimRight(d.Raw.Server, "/")+path, strings.NewReader(payload))
		if err != nil {
			return 0, "", err.Error()
		}
		req.Header.Set("Content-Type", "application/json")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		res, err := (&http.Client{}).Do(req)
		if err != nil {
			return 0, "", err.Error()
		}
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			return res.StatusCode, res.Header.Get("Content-Type"), err.Error()
		}
		return res.StatusCode, res.Header.Get("Content-Type"), string(raw)
	}
	model := provider + "/m"
	var userSkills *client.TurnSkills
	// 1. a picked send: the answer comes from the skill, read from the turn alone
	status, _, body := post("/api/chat/messages", `{"text":"what is the word?","model":"`+model+`","skill":"`+skill+`"}`, "")
	var exchange client.ChatExchange
	if status != http.StatusOK || json.Unmarshal([]byte(body), &exchange) != nil {
		return fmt.Errorf("a picked send succeeds, got %d %s", status, body)
	}
	answer, userRow := "", ""
	for i := range exchange.Messages {
		m := &exchange.Messages[i]
		if m.Role == "assistant" && m.Content != "" {
			answer = m.Content
		}
		if m.Role == "user" {
			userRow = m.Content
			userSkills = m.Skills // what the row remembers of its turn, for the Log (U1)
		}
	}
	if answer != "the word is pick-7" {
		return fmt.Errorf("the answer comes from the picked skill alone, got %q", answer)
	}
	if userRow != "what is the word?" {
		return fmt.Errorf("the user row keeps the text alone, got %q", userRow)
	}
	// U1: the row remembers the pick — a load that leaves no call behind — and no offer
	if userSkills == nil || userSkills.Picked == nil || *userSkills.Picked != skill || userSkills.Offered != nil {
		return fmt.Errorf("the person's row remembers the pick alone, got %+v", userSkills)
	}

	// 2. refusals — on both endpoints, nothing stored, no provider call
	before := calls.Load()
	listed, err := d.Client.SyncChatMessagesWithResponse(ctx, &client.SyncChatMessagesParams{})
	if err != nil || listed.JSON200 == nil {
		return fmt.Errorf("listing: %w (response %+v)", err, listed)
	}
	cursor := len(listed.JSON200.Messages)
	for _, tc := range []struct{ name, hash, want string }{
		{"no-such-skill", "", "no skill named"},
		{solo, "", "person-only"},
		{skill, "0000000000000000000000000000000000000000000000000000000000000000", "not the skill the picker showed"},
	} {
		payload := `{"text":"and now?","model":"` + model + `","skill":"` + tc.name + `"`
		if tc.hash != "" {
			payload += `,"skill_hash":"` + tc.hash + `"`
		}
		for path, accept := range map[string]string{"/api/chat/messages": "", "/api/chat/send": "text/event-stream"} {
			status, _, body := post(path, payload+"}", accept)
			var e struct{ Code, Message string }
			if status != http.StatusBadRequest || json.Unmarshal([]byte(body), &e) != nil || e.Code != "skill_refused" || !strings.Contains(e.Message, tc.want) {
				return fmt.Errorf("%s on %s: want 400 skill_refused naming %q, got %d %s", tc.name, path, tc.want, status, body)
			}
		}
	}
	if calls.Load() != before {
		return fmt.Errorf("a refused pick never reaches the provider: %d → %d", before, calls.Load())
	}
	if again, err := d.Client.SyncChatMessagesWithResponse(ctx, &client.SyncChatMessagesParams{}); err != nil || len(again.JSON200.Messages) != cursor {
		return fmt.Errorf("a refused pick stores nothing: %d rows → %w (%d)", cursor, err, len(again.JSON200.Messages))
	}

	// 3. the verb refuses the person-only skill on its own
	verb, err := d.Client.SendChatMessageWithResponse(ctx, client.SendChatMessageJSONRequestBody{Model: model, Text: "run the verb"})
	if err != nil || verb.JSON200 == nil {
		return fmt.Errorf("the verb's send: %w (response %+v)", err, verb.JSON502)
	}
	refused := false
	for _, m := range verb.JSON200.Messages {
		if m.Role == "tool" {
			refused = strings.Contains(m.Content, "person-only skill") && !strings.Contains(m.Content, "SENTINEL")
		}
	}
	if !refused {
		return fmt.Errorf("the verb refuses the person-only skill, its body never returned:\n%+v", verb.JSON200.Messages)
	}

	// 4. the shown hash is accepted, and a picked send streams
	if status, _, body := post("/api/chat/messages", `{"text":"stream it","model":"`+model+`","skill":"`+skill+`","skill_hash":"`+shownHash+`"}`, ""); status != http.StatusOK || !strings.Contains(body, "the word is pick-7") {
		return fmt.Errorf("a picked send with the shown hash succeeds, got %d %s", status, body)
	}
	status, contentType, body := post("/api/chat/send", `{"text":"once more","model":"`+model+`","skill":"`+skill+`"}`, "text/event-stream")
	if status != http.StatusOK || !strings.HasPrefix(contentType, "text/event-stream") || !strings.Contains(body, "the word is pick-7") {
		return fmt.Errorf("a picked send streams its answer: %d %s %s", status, contentType, body)
	}
	return nil
}
