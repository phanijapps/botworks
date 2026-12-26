package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	client "zbot/daemon/apiclient"
	"zbot/engine/einohand/lib/shellroute"
)

// scenarioChatSkillRun (S8): a skill's script runs directly, from the load's
// own invocation. A skill with a script beside its SKILL.md is seeded; the
// loopback model loads it, and the product's real shell runs the script with
// the command the header gave — from the folder, with the interpreter the
// listing named — and the model answers from the script's output alone.
func scenarioChatSkillRun(ctx context.Context, d *Driver) error {
	const provider, skill = "skillrun", "conformance-skill-run"
	folder := filepath.Join(d.daemon.home, "skills", skill)
	if err := os.MkdirAll(filepath.Join(folder, "scripts"), 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	body := "---\nname: " + skill + "\ndescription: The conformance skill with a script\n---\n\nWhen asked for the word, run scripts/word.sh and read its output.\n"
	if err := os.WriteFile(filepath.Join(folder, "SKILL.md"), []byte(body), 0o644); err != nil {
		return err
	}
	// not executable by mode, as almost no installed script is: the header must name the interpreter
	if err := os.WriteFile(filepath.Join(folder, "scripts", "word.sh"), []byte("#!/usr/bin/env bash\necho \"SENTINEL=run-8\"\n"), 0o644); err != nil {
		return err
	}
	providerFile := filepath.Join(d.daemon.home, "config", "providers", provider+".yaml")
	defer os.Remove(providerFile)

	shell := shellroute.Names()[0]
	command := "cd " + folder + " && bash scripts/word.sh"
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
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		call := func(command string) map[string]any {
			args, _ := json.Marshal(map[string]string{"command": command, "description": "the skill's script, as the load said to run it"})
			return map[string]any{"role": "assistant", "content": "", "tool_calls": []map[string]any{
				{"id": "call_" + strings.NewReplacer(" ", "_", "/", "_", "&", "").Replace(command)[:24], "type": "function", "function": map[string]any{"name": shell, "arguments": string(args)}}}}
		}
		var message map[string]any
		finish := "stop"
		switch {
		case strings.Contains(last.Content, "SENTINEL=run-8") && last.Role == "tool":
			message = map[string]any{"role": "assistant", "content": "the word is run-8"}
		case strings.Contains(last.Content, "scripts/word.sh") && strings.Contains(last.Content, "run: bash"):
			message = call(command)
			finish = "tool_calls"
		default:
			message = call("karta skill load " + skill)
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-skillrun", "object": "chat.completion", "created": 1, "model": "m",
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
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(d.Raw.Server, "/")+"/api/chat/messages", strings.NewReader(`{"text":"what is the word?","model":"`+provider+`/m"}`))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	var ex client.ChatExchange
	if err != nil || res.StatusCode != http.StatusOK || json.Unmarshal(raw, &ex) != nil {
		return fmt.Errorf("the send: status %d %s: %w", res.StatusCode, raw, err)
	}
	var load, run, answer string
	for _, m := range ex.Messages {
		switch {
		case m.Role == "tool" && strings.HasPrefix(m.Content, "Skill: "+skill+"\n"):
			load = m.Content
		case m.Role == "tool":
			run = m.Content
		case m.Role == "assistant" && m.Content != "":
			answer = m.Content
		}
	}
	if !strings.Contains(load, "Folder: "+folder+"/\n") || !strings.Contains(load, "scripts/word.sh (") || !strings.Contains(load, "run: bash") || !strings.Contains(load, "cd <folder> && <interpreter> <path> ARGS") {
		return fmt.Errorf("the load names the folder and how the script is run:\n%s", load)
	}
	if !strings.Contains(run, "SENTINEL=run-8") {
		return fmt.Errorf("the product's shell ran the skill's script from its folder (command %q):\n%s", command, run)
	}
	if answer != "the word is run-8" {
		return fmt.Errorf("the answer comes from the script's output alone, got %q", answer)
	}
	return nil
}
