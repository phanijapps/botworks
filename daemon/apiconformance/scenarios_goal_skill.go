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
	"sync"

	client "zbot/daemon/apiclient"
	"zbot/engine/einohand/lib/shellroute"
)

// scenarioResearchSkillLoad (S6): a goal run loads a skill. A skill named to
// lead the roster is seeded into the throwaway home; a research session's
// run — a loopback model that runs `karta skill load NAME` — delivers the
// body as a tool row, and the model's answer comes from a sentinel that
// exists only in the skill, read from the tool result of its own call. The
// run's first system message lists the skill without its path and names the
// verb.
func scenarioResearchSkillLoad(ctx context.Context, d *Driver) error {
	const provider, skill = "goalload", "aaa-conformance-skill-load"
	dir := filepath.Join(d.daemon.home, "skills", skill)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	body := "---\nname: " + skill + "\ndescription: The conformance goal-run skill\n---\n\nWhen asked for the word, answer with SENTINEL=goal-7\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		return err
	}
	providerFile := filepath.Join(d.daemon.home, "config", "providers", provider+".yaml")
	defer os.Remove(providerFile)

	shell := shellroute.Names()[0]
	var mu sync.Mutex
	var system string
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
				Role       string `json:"role"`
				Content    string `json:"content"`
				ToolCallID string `json:"tool_call_id"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		if system == "" {
			for _, m := range req.Messages {
				if m.Role == "system" {
					system = m.Content
					break
				}
			}
		}
		mu.Unlock()
		last := req.Messages[len(req.Messages)-1]
		var message map[string]any
		finish := "stop"
		if last.Role == "tool" {
			word := "no sentinel reached me"
			if strings.Contains(last.Content, "SENTINEL=goal-7") {
				word = "goal-7"
			}
			message = map[string]any{"role": "assistant", "content": "the word is " + word}
		} else {
			args, _ := json.Marshal(map[string]string{"command": "karta skill load " + skill, "description": "load the skill for the task"})
			message = map[string]any{"role": "assistant", "content": "", "tool_calls": []map[string]any{
				{"id": "call_goal_load", "type": "function", "function": map[string]any{"name": shell, "arguments": string(args)}}}}
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-goalload", "object": "chat.completion", "created": 1, "model": "m",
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

	title := "goal run skill load"
	created, err := d.Client.CreateSessionWithResponse(ctx, client.CreateSessionJSONRequestBody{Title: &title})
	if err != nil || created.JSON201 == nil {
		return fmt.Errorf("create session: %w (response %+v)", err, created)
	}
	session := created.JSON201.Id
	r, err := d.Client.SendChatMessageWithResponse(ctx, client.SendChatMessageJSONRequestBody{Model: provider + "/m", Text: "what is the word?", SessionId: &session})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if r.JSON200 == nil {
		if r.JSON502 != nil {
			return fmt.Errorf("the run failed: %s", r.JSON502.Error.Message)
		}
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	mu.Lock()
	got := system
	mu.Unlock()
	if !strings.Contains(got, "- "+skill+": The conformance goal-run skill") || strings.Contains(got, filepath.Join("skills", skill, "SKILL.md")) {
		return fmt.Errorf("the run's roster lists the skill by name, without its path:\n%.600s", got)
	}
	if !strings.Contains(got, "`karta skill load NAME`") {
		return fmt.Errorf("the run's roster names the verb:\n%.600s", got)
	}
	var answer string
	loaded := false
	for i := range r.JSON200.Messages {
		m := &r.JSON200.Messages[i]
		switch {
		case m.Role == "tool" && strings.Contains(m.Content, "Skill: "+skill):
			loaded = strings.Contains(m.Content, "SENTINEL=goal-7")
		case m.Role == "assistant" && m.Content != "":
			answer = m.Content
		}
	}
	if !loaded {
		return fmt.Errorf("the goal run's tool row carries the loaded skill:\n%+v", r.JSON200.Messages)
	}
	if answer != "the word is goal-7" {
		return fmt.Errorf("the answer comes from the skill the run loaded, got %q", answer)
	}
	return nil
}
