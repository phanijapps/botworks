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

// scenarioChatSkillRead (S8): a skill's other files. A skill with a reference
// beside its SKILL.md is seeded; the loopback model loads it, reads the
// reference through the verb, and answers from a sentinel that exists only
// in that file. The load's tool row lists the file; the read's row carries
// it; a file that is not there is refused by name, with the folder's real
// contents — never a silent nothing.
func scenarioChatSkillRead(ctx context.Context, d *Driver) error {
	const provider, skill = "skillread", "conformance-skill-read"
	dir := filepath.Join(d.daemon.home, "skills", skill)
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	body := "---\nname: " + skill + "\ndescription: The conformance skill with a reference\n---\n\nWhen asked for the word, read references/notes.md first.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "references", "notes.md"), []byte("The word is SENTINEL=read-7.\n"), 0o644); err != nil {
		return err
	}
	providerFile := filepath.Join(d.daemon.home, "config", "providers", provider+".yaml")
	defer os.Remove(providerFile)

	shell := shellroute.Names()[0]
	call := func(command string) map[string]any {
		args, _ := json.Marshal(map[string]string{"command": command, "description": "the skill's file"})
		return map[string]any{"role": "assistant", "content": "", "tool_calls": []map[string]any{
			{"id": "call_" + strings.NewReplacer("karta ", "", " ", "_", "/", "_").Replace(command), "type": "function", "function": map[string]any{"name": shell, "arguments": string(args)}}}}
	}
	var sawListing bool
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
		var message map[string]any
		finish := "stop"
		switch {
		case strings.Contains(last.Content, "read the missing one") && last.Role == "user":
			message = call("karta skill read " + skill + " references/nope.md")
			finish = "tool_calls"
		case strings.Contains(last.Content, "was not read"):
			message = map[string]any{"role": "assistant", "content": "the file is not there; I will not guess its word"}
		case strings.Contains(last.Content, "SENTINEL=read-7"):
			message = map[string]any{"role": "assistant", "content": "the word is read-7"}
		case strings.Contains(last.Content, "Files beside it: references/notes.md"):
			sawListing = true
			message = call("karta skill read " + skill + " references/notes.md")
			finish = "tool_calls"
		default:
			message = call("karta skill load " + skill)
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-skillread", "object": "chat.completion", "created": 1, "model": "m",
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
	post := func(text string) (client.ChatExchange, error) {
		req, err := http.NewRequest(http.MethodPost, strings.TrimRight(d.Raw.Server, "/")+"/api/chat/messages", strings.NewReader(`{"text":"`+text+`","model":"`+provider+`/m"}`))
		if err != nil {
			return client.ChatExchange{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := (&http.Client{}).Do(req)
		if err != nil {
			return client.ChatExchange{}, err
		}
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		var ex client.ChatExchange
		if err != nil || res.StatusCode != http.StatusOK || json.Unmarshal(raw, &ex) != nil {
			return client.ChatExchange{}, fmt.Errorf("status %d %s: %w", res.StatusCode, raw, err)
		}
		return ex, nil
	}
	toolRows := func(ex client.ChatExchange) []string {
		var out []string
		for _, m := range ex.Messages {
			if m.Role == "tool" {
				out = append(out, m.Content)
			}
		}
		return out
	}

	ex, err := post("what is the word?")
	if err != nil {
		return fmt.Errorf("the send: %w", err)
	}
	rows := toolRows(ex)
	if len(rows) != 2 || !strings.HasPrefix(rows[0], "Skill: "+skill+"\n") || !strings.Contains(rows[0], "Files beside it: references/notes.md") || strings.Contains(rows[0], "SENTINEL") {
		return fmt.Errorf("the load lists the file beside the skill and carries no file text:\n%s", strings.Join(rows, "\n---\n"))
	}
	if !sawListing || !strings.HasPrefix(rows[1], "File "+skill+"/references/notes.md") || !strings.Contains(rows[1], "SENTINEL=read-7") {
		return fmt.Errorf("the model read the reference through the verb, whole:\n%s", strings.Join(rows, "\n---\n"))
	}
	answer := ""
	for _, m := range ex.Messages {
		if m.Role == "assistant" && m.Content != "" {
			answer = m.Content
		}
	}
	if answer != "the word is read-7" {
		return fmt.Errorf("the answer comes from the file alone, got %q", answer)
	}

	ex, err = post("read the missing one")
	if err != nil {
		return fmt.Errorf("the second send: %w", err)
	}
	rows = toolRows(ex)
	if len(rows) != 1 || !strings.Contains(rows[0], `"references/nope.md" in "`+skill+`" was not read`) || !strings.Contains(rows[0], "The folder holds: references/notes.md") || !strings.Contains(rows[0], "You have not read it; do not proceed as if you had.") {
		return fmt.Errorf("a missing file is refused by name with the folder's real contents:\n%s", strings.Join(rows, "\n---\n"))
	}
	return nil
}
