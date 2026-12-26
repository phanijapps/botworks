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
	"time"

	c "zbot/daemon/apiclient"
)

// scenarioResearchOneSchema (23): a goal run through the research path
// against a scripted fake model the product reaches over loopback. On the
// einohand build the model is offered EXACTLY one tool definition (bash)
// and its `karta help` call comes back as a tool row under `bash`; on the
// eino build the same run completes (the fake answers without a tool, since
// that build offers no bash). The intent analysis is answered with a 500:
// its failure is a valid run state, so the engine runs either way.
func scenarioResearchOneSchema(ctx context.Context, d *Driver) error {
	defer func() { _ = os.Remove(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml")) }()
	var mu sync.Mutex
	var bashRequests int
	var toolCounts []int
	help := map[string]any{"command": "karta help", "description": "List the verbs this run may use"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.Error(w, "not a chat completion", http.StatusNotFound)
			return
		}
		var req struct {
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		hasBash := false
		for _, t := range req.Tools {
			if t.Function.Name == "bash" {
				hasBash = true
			}
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case hasBash:
			toolCounts = append(toolCounts, len(req.Tools))
			bashRequests++
			if bashRequests == 1 {
				writeCompletion(w, "", []map[string]any{{"id": "call_help", "type": "function", "function": map[string]any{"name": "bash", "arguments": mustJSON(help)}}}, "tool_calls")
				return
			}
			writeCompletion(w, "done: listed what I can use", nil, "stop")
		case len(req.Tools) > 0:
			// the eino build's run: typed tools, no bash — finish plainly
			writeCompletion(w, "done", nil, "stop")
		default:
			// the intent analysis (no tools): fail it; the run proceeds
			http.Error(w, "analysis unavailable in this scenario", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	// a provider the product can reach: the fake model over loopback
	if err := os.MkdirAll(filepath.Join(d.daemon.home, "config", "providers"), 0o755); err != nil {
		return err
	}
	yaml := "name: fake\ntype: openai-compatible\nbase_url: " + srv.URL + "/v1\napi_key: \"\"\n"
	if err := os.WriteFile(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml"), []byte(yaml), 0o644); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, "fake"); err != nil {
		return err
	}

	title := "one schema"
	created, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	if created.JSON201 == nil {
		return fmt.Errorf("create session: status %s", status(created.HTTPResponse))
	}
	session := created.JSON201.Id
	r, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "list what you can do", SessionId: &session})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if r.JSON200 == nil {
		if r.JSON502 != nil {
			return fmt.Errorf("the research run failed: %s", r.JSON502.Error.Message)
		}
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	mu.Lock()
	counts, bashCalls := append([]int(nil), toolCounts...), bashRequests
	mu.Unlock()
	var toolRows int
	for _, m := range r.JSON200.Messages {
		if m.Role == "tool" && m.ToolName != nil && *m.ToolName == "bash" {
			toolRows++
			if !strings.Contains(m.Content, "Karta capabilities") {
				return fmt.Errorf("the bash tool row does not read as karta help's answer: %q", m.Content)
			}
		}
	}
	if Target() == "product-hand" {
		if len(counts) == 0 {
			return fmt.Errorf("the hand build never reached the fake model with a bash tool")
		}
		for _, n := range counts {
			if n != 1 {
				return fmt.Errorf("the einohand build offered %d tool definitions; the run must offer exactly one", n)
			}
		}
		if bashCalls < 2 || toolRows < 1 {
			return fmt.Errorf("the one-schema run did not complete its karta help round: %d bash requests, %d tool rows", bashCalls, toolRows)
		}
	}
	return nil
}

func writeCompletion(w http.ResponseWriter, content string, calls []map[string]any, finish string) {
	msg := map[string]any{"role": "assistant", "content": content}
	if len(calls) > 0 {
		msg["tool_calls"] = calls
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "chatcmpl-fake", "object": "chat.completion", "created": 1, "model": "m",
		"choices": []map[string]any{{"index": 0, "message": msg, "finish_reason": finish}},
		"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
	})
}

// waitForProvider waits for the provider file to be loaded and listed.
func waitForProvider(ctx context.Context, d *Driver, provider string) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		r, err := d.Raw.ListProviders(ctx)
		if err == nil && r.StatusCode == http.StatusOK {
			var body struct {
				Providers []struct {
					Name string `json:"name"`
				} `json:"providers"`
			}
			if json.NewDecoder(r.Body).Decode(&body) == nil {
				for _, p := range body.Providers {
					if p.Name == provider {
						return nil
					}
				}
			}
		}
		_ = r.Body.Close()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return fmt.Errorf("provider %q was not listed within 15s", provider)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
