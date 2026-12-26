package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	client "zbot/daemon/apiclient"
	"zbot/engine/einohand/lib/shellroute"
)

// scenarioChatCachedTokens (S0): a provider reports the input it served from
// its prompt cache — in the spelling a real endpoint uses — over two rounds
// of an exchange: a tool call reporting 800, then the answer reporting zero.
// The answer row carries the sum, 800, in the exchange's response and in the
// transcript's listing, matched by id. A later exchange whose round reports
// nothing leaves the field absent in both places. Quick Chat is the default
// session, shared with the other chat scenarios; rows are matched by id.
func scenarioChatCachedTokens(ctx context.Context, d *Driver) error {
	const provider = "cachedtokens"
	providerFile := filepath.Join(d.daemon.home, "config", "providers", provider+".yaml")
	defer os.Remove(providerFile) // a uniquely named loopback provider, cleaned up
	shell := shellroute.Names()[0]
	call := map[string]any{"command": "karta help", "description": "List the verbs this run may use"}
	var round atomic.Int32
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
		var message map[string]any
		var usage map[string]any
		finish := "stop"
		switch round.Add(1) {
		case 1: // a tool round, 800 of its input served from the cache
			message = map[string]any{"role": "assistant", "content": "", "tool_calls": []map[string]any{
				{"id": "call_cached", "type": "function", "function": map[string]any{"name": shell, "arguments": mustJSON(call)}}}}
			usage = map[string]any{"prompt_tokens": 1000, "completion_tokens": 5, "prompt_tokens_details": map[string]any{"cached_tokens": 800}}
			finish = "tool_calls"
		case 2: // the answer: a reported zero
			message = map[string]any{"role": "assistant", "content": "the verbs are listed"}
			usage = map[string]any{"prompt_tokens": 1100, "completion_tokens": 1, "prompt_tokens_details": map[string]any{"cached_tokens": 0}}
		default: // the next exchange: nothing reported
			message = map[string]any{"role": "assistant", "content": "quiet"}
			usage = map[string]any{"prompt_tokens": 10, "completion_tokens": 1}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-cached", "object": "chat.completion", "created": 1, "model": "m",
			"choices": []map[string]any{{"index": 0, "message": message, "finish_reason": finish}},
			"usage":   usage,
		})
	}))
	defer srv.Close()
	if err := os.MkdirAll(filepath.Dir(providerFile), 0o755); err != nil {
		return err
	}
	yaml := "name: " + provider + "\ntype: openai-compatible\nbase_url: " + srv.URL + "/v1\napi_key: \"\"\n"
	if err := os.WriteFile(providerFile, []byte(yaml), 0o644); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, provider, srv.URL); err != nil {
		return err
	}
	// the transcript's newest page, the default session (Quick Chat)
	last := 0
	answerOf := func(res *client.ChatExchange, content string) (*client.ChatMessage, error) {
		for i := range res.Messages {
			if m := &res.Messages[i]; m.Role == "assistant" && m.Content == content {
				return m, nil
			}
		}
		return nil, fmt.Errorf("no answer row %q in the exchange:\n%+v", content, res.Messages)
	}
	listed := func(id string) (*client.ChatMessage, error) {
		r, err := d.Client.SyncChatMessagesWithResponse(ctx, &client.SyncChatMessagesParams{BeforeSeq: &last})
		if err != nil {
			return nil, err
		}
		if r.JSON200 == nil {
			return nil, fmt.Errorf("listing: status %d", r.StatusCode())
		}
		for i := range r.JSON200.Messages {
			if m := &r.JSON200.Messages[i]; m.Id == id {
				return m, nil
			}
		}
		return nil, fmt.Errorf("row %s is not in the transcript's listing", id)
	}

	// 1. two rounds, 800 and a reported zero: the sum is 800, in both places
	res, err := d.Client.SendChatMessageWithResponse(ctx, client.SendChatMessageJSONRequestBody{Model: provider + "/m", Text: "what can you do?"})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if res.JSON200 == nil {
		return fmt.Errorf("send: status %d %+v", res.StatusCode(), res.JSON502)
	}
	answer, err := answerOf(res.JSON200, "the verbs are listed")
	if err != nil {
		return err
	}
	if answer.CachedTokens == nil || *answer.CachedTokens != 800 {
		return fmt.Errorf("the exchange's answer row must carry cached_tokens 800 (800 over a tool round, then a reported zero): %+v", answer)
	}
	row, err := listed(answer.Id)
	if err != nil {
		return err
	}
	if row.CachedTokens == nil || *row.CachedTokens != 800 {
		return fmt.Errorf("the listed transcript row must carry cached_tokens 800, matched by id: %+v", row)
	}

	// 2. an exchange whose round reports nothing: the field is absent
	res, err = d.Client.SendChatMessageWithResponse(ctx, client.SendChatMessageJSONRequestBody{Model: provider + "/m", Text: "and now?"})
	if err != nil || res.JSON200 == nil {
		return fmt.Errorf("second send: %w (response %+v)", err, res)
	}
	answer, err = answerOf(res.JSON200, "quiet")
	if err != nil {
		return err
	}
	if answer.CachedTokens != nil {
		return fmt.Errorf("no round reported: the field is absent, got %d", *answer.CachedTokens)
	}
	row, err = listed(answer.Id)
	if err != nil {
		return err
	}
	if row.CachedTokens != nil {
		return fmt.Errorf("no round reported: the listed row's field is absent too, got %d", *row.CachedTokens)
	}
	return nil
}

// scenarioChatSkillLoad (S1): `karta skill load NAME` in a Quick Chat
// exchange, through the binary. A uniquely named skill is seeded into the
// throwaway home after boot and cleaned up; a unique loopback provider runs
// the verb in its first round and, in its second, answers from a sentinel
// that exists only in the loaded body. The transcript's tool row carries the
// body under its header and the answer carries the sentinel; the listing
// returns the same row by id; the event stream carries a tool_call frame
// naming skill_load.
func scenarioChatSkillLoad(ctx context.Context, d *Driver) error {
	const provider, skill = "skillload", "conformance-skill-load"
	home := d.daemon.home
	skillDir := filepath.Join(home, "skills", skill)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(skillDir)
	body := "---\nname: " + skill + "\ndescription: The conformance skill\n---\n\nWhen asked for the word, answer with SENTINEL=quartz-7\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(body), 0o644); err != nil {
		return err
	}
	providerFile := filepath.Join(home, "config", "providers", provider+".yaml")
	defer os.Remove(providerFile)
	shell := shellroute.Names()[0]
	var round atomic.Int32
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
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var message map[string]any
		switch round.Add(1) {
		case 1: // find nothing, load the skill
			args, _ := json.Marshal(map[string]string{"command": "karta skill load " + skill, "description": "load the skill for this task"})
			message = map[string]any{"role": "assistant", "content": "", "tool_calls": []map[string]any{
				{"id": "call_load", "type": "function", "function": map[string]any{"name": shell, "arguments": string(args)}}}}
		default: // answer from the sentinel, which only the loaded body carries
			word := ""
			for i := len(req.Messages) - 1; i >= 0; i-- {
				if m := req.Messages[i]; m.Role == "tool" {
					if at := strings.Index(m.Content, "SENTINEL="); at >= 0 {
						word = strings.TrimSpace(strings.SplitN(m.Content[at+len("SENTINEL="):], "\n", 2)[0])
					}
					break
				}
			}
			if word == "" {
				message = map[string]any{"role": "assistant", "content": "no sentinel reached me"}
			} else {
				message = map[string]any{"role": "assistant", "content": "the word is " + word}
			}
		}
		finish := "stop"
		if round.Load() == 1 {
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-skillload", "object": "chat.completion", "created": 1, "model": "m",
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
	res, err := d.Client.SendChatMessageWithResponse(ctx, client.SendChatMessageJSONRequestBody{Model: provider + "/m", Text: "what is the word?"})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if res.JSON200 == nil {
		return fmt.Errorf("send: status %d %+v", res.StatusCode(), res.JSON502)
	}
	var answerID, toolRow string
	for i := range res.JSON200.Messages {
		m := &res.JSON200.Messages[i]
		switch {
		case m.Role == "tool" && m.ToolName != nil && *m.ToolName == "skill_load": // the row names the capability that ran
			toolRow = m.Content
		case m.Role == "assistant" && m.Content != "":
			answerID = m.Id
			if m.Content != "the word is quartz-7" {
				return fmt.Errorf("the answer must come from the loaded body, got %q", m.Content)
			}
		}
	}
	if !strings.HasPrefix(toolRow, "Skill: "+skill+"\nSource: user\n") || !strings.Contains(toolRow, "SENTINEL=quartz-7") {
		return fmt.Errorf("the tool row must carry the loaded body under its header:\n%q", toolRow)
	}
	listed, err := d.Client.SyncChatMessagesWithResponse(ctx, &client.SyncChatMessagesParams{})
	if err != nil || listed.JSON200 == nil {
		return fmt.Errorf("listing: %w (response %+v)", err, listed)
	}
	found := false
	for i := range listed.JSON200.Messages {
		if m := &listed.JSON200.Messages[i]; m.Id == answerID {
			found = m.Content == "the word is quartz-7"
		}
	}
	if !found {
		return fmt.Errorf("the listing must return the answer row %s by id", answerID)
	}
	// the session's event stream replays the durable Timeline: the frame is there
	frames, errs, stop, err := d.Stream(ctx, "default")
	if err != nil {
		return fmt.Errorf("the events stream: %w", err)
	}
	defer stop()
	if err := awaitTool(frames, errs, "skill_load"); err != nil {
		return fmt.Errorf("the event stream: %w", err)
	}
	return nil
}
