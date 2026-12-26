package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	c "zbot/daemon/apiclient"
	"zbot/engine/einohand/lib/shellroute"
)

// scenarioResearchOneSchema (23): a goal run through the research path
// against a scripted fake model the product reaches over loopback: the
// model is offered EXACTLY one tool definition (bash) and its `karta help`
// call comes back as a tool row under `bash`. A tool-free answer would end
// the run at once, so the fake always asks for the tool first.
func scenarioResearchOneSchema(ctx context.Context, d *Driver) error {
	defer func() { _ = os.Remove(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml")) }()
	srv, seen := startOneSchemaModel()
	defer srv.Close()
	// a provider the product can reach: the fake model over loopback
	if err := oneSchemaProvider(d, srv.URL); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, "fake", srv.URL); err != nil {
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
	counts, bashCalls := seen.snapshot()
	var toolRows int
	for _, m := range r.JSON200.Messages {
		if m.Role == "tool" && m.ToolName != nil && *m.ToolName == shellroute.Names()[0] {
			toolRows++
			if !strings.Contains(m.Content, "Karta capabilities") {
				return fmt.Errorf("the bash tool row does not read as karta help's answer: %q", m.Content)
			}
		}
	}
	if len(counts) == 0 {
		return fmt.Errorf("the product never reached the fake model with a bash tool")
	}
	for _, n := range counts {
		if n != len(shellroute.Names()) {
			return fmt.Errorf("the product offered %d tool definitions; expected %v", n, shellroute.Names())
		}
	}
	if bashCalls < 2 || toolRows < 1 {
		return fmt.Errorf("the one-schema run did not complete its karta help round: %d bash requests, %d tool rows", bashCalls, toolRows)
	}
	return nil
}

// scenarioResearchShellByDefault (20): a research run whose scripted
// model runs a PLAIN command and then a ward verb. The plain command
// executes as the `shell` capability (no ward_required refusal); `karta
// ward list` executes as `ward_list`.
func scenarioResearchShellByDefault(ctx context.Context, d *Driver) error {
	defer func() { _ = os.Remove(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml")) }()
	step := 0
	analysisCalls := 0 // requests with no tools: the intent analysis (28: none on the one engine)
	systemPrompt := "" // the run's first system message: the budget and the hand protocol are told there
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.Error(w, "not a chat completion", http.StatusNotFound)
			return
		}
		var req struct {
			Tools []struct {
				Function struct{ Name string } `json:"function"`
			} `json:"tools"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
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
		if hasBash && systemPrompt == "" {
			for _, m := range req.Messages {
				if m.Role == "system" {
					systemPrompt = m.Content
					break
				}
			}
		}
		if !hasBash {
			// the one engine always offers bash: a request without it is an
			// analysis call (no tools) or a stray — both fail, both counted
			analysisCalls++
			http.Error(w, "a request without the bash tool: no analysis, no other engine", http.StatusInternalServerError)
			return
		}
		step++
		switch step {
		case 1:
			writeCompletion(w, "", []map[string]any{{"id": "call_ls", "type": "function", "function": map[string]any{"name": "bash",
				"arguments": mustJSON(map[string]string{"command": "echo shell-by-default > marker.txt && cat marker.txt", "description": "A plain command, no ward"})}}}, "tool_calls")
		case 2:
			writeCompletion(w, "", []map[string]any{{"id": "call_wards", "type": "function", "function": map[string]any{"name": "bash",
				"arguments": mustJSON(map[string]string{"command": "karta ward list", "description": "List the wards"})}}}, "tool_calls")
		case 3:
			// a script that calls karta: the real shim, the `karta` client
			// beside the product, the run's bridge, the engine's help — end to end
			writeCompletion(w, "", []map[string]any{{"id": "call_script", "type": "function", "function": map[string]any{"name": "bash",
				"arguments": mustJSON(map[string]string{"command": "echo \"$(karta help | head -c 24)\"", "description": "A script calling karta"})}}}, "tool_calls")
		default:
			writeCompletion(w, "done: the shell is the default", nil, "stop")
		}
	}))
	defer srv.Close()
	if err := os.MkdirAll(filepath.Join(d.daemon.home, "config", "providers"), 0o755); err != nil {
		return err
	}
	yaml := "name: fake\ntype: openai-compatible\nbase_url: " + srv.URL + "/v1\napi_key: \"\"\n"
	if err := os.WriteFile(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml"), []byte(yaml), 0o644); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, "fake", srv.URL); err != nil {
		return err
	}
	title := "shell by default"
	created, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	if created.JSON201 == nil {
		return fmt.Errorf("create session: status %s", created.HTTPResponse.Status)
	}
	r, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "show me the shell works", SessionId: &created.JSON201.Id})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if r.JSON200 == nil {
		return fmt.Errorf("send: status %s", r.HTTPResponse.Status)
	}
	var shellRow, wardRow, scriptRow, markerRow int
	for _, m := range r.JSON200.Messages {
		if m.Role == "tool" && m.ToolName != nil {
			if *m.ToolName == "shell" {
				shellRow++
				if strings.Contains(m.Content, "ward_required") || strings.Contains(m.Content, "WARNING: sonic") {
					return fmt.Errorf("a shell row carries a refusal or startup noise: %q", m.Content)
				}
			}
			if *m.ToolName == "shell" && strings.Contains(m.Content, "shell-by-default") {
				markerRow++
			}
			if *m.ToolName == "wards" { // `karta ward list` is the ward index (20)
				wardRow++
			}
		}
	}
	var rowsDebug strings.Builder
	for i, m := range r.JSON200.Messages {
		fmt.Fprintf(&rowsDebug, "\n  row %d role=%s tool=%v content=%.200q", i, m.Role, m.ToolName, m.Content)
	}
	// the script's own step: a `shell` row whose output carries karta help's
	// first words — the bridge answered through the real client
	for _, m := range r.JSON200.Messages {
		if m.Role == "tool" && m.ToolName != nil && *m.ToolName == "shell" && strings.Contains(m.Content, "Karta capabilities") {
			scriptRow++
		}
	}
	if shellRow != 2 || wardRow != 1 || scriptRow != 1 || markerRow != 1 {
		return fmt.Errorf("the one engine's run: shell rows %d (want 2: the plain command and the script), marker rows %d, ward index rows %d, script rows %d%s", shellRow, markerRow, wardRow, scriptRow, rowsDebug.String())
	}
	mu.Lock()
	analysed := analysisCalls
	mu.Unlock()
	if analysed != 0 {
		return fmt.Errorf("the one engine made %d analysis call(s) before the run — 28 retired the analyst there", analysed)
	}
	// what the model is told instead: the budget, and the ward guidance
	// as text (a ward is for work worth keeping; work by script)
	for _, want := range []string{"<budget>\nStep budget: ", "</budget>", "<protocol>", "Do the work by script", "karta ward create"} {
		if !strings.Contains(systemPrompt, want) {
			return fmt.Errorf("the one engine's system prompt lacks %q", want)
		}
	}
	if strings.Contains(systemPrompt, "<task_analysis>") {
		return fmt.Errorf("the one engine's system prompt carries a task analysis without an analyst")
	}
	// the Timeline's durable row, replayed by a fresh stream
	if err := noAnalysisRow(ctx, d, created.JSON201.Id); err != nil {
		return fmt.Errorf("research.shell-by-default: %w", err)
	}
	log.Printf("apiconformance: research.shell-by-default: no analysis row — the pre-run analyst left (38b)")
	return nil
}

// scenarioChatShellByDefault (20): a Quick Chat exchange whose scripted
// model runs a PLAIN command — it executes as the
// `shell` capability in the chat's run directory (no ward, no bridge),
// the tool row carries the command's output and no ward_use refusal.
func scenarioChatShellByDefault(ctx context.Context, d *Driver) error {
	defer func() { _ = os.Remove(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml")) }()
	step := 0
	noBash := 0 // a chat request without the bash tool (the one engine always offers it)
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.Error(w, "not a chat completion", http.StatusNotFound)
			return
		}
		var req struct {
			Tools []struct {
				Function struct{ Name string } `json:"function"`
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
		if !hasBash { // the one engine always offers bash: counted, failed
			noBash++
			http.Error(w, "a chat request without the bash tool", http.StatusInternalServerError)
			return
		}
		step++
		if step == 1 {
			writeCompletion(w, "", []map[string]any{{"id": "call_echo", "type": "function", "function": map[string]any{"name": "bash",
				"arguments": mustJSON(map[string]string{"command": "echo plain-in-chat", "description": "a plain command in chat"})}}}, "tool_calls")
			return
		}
		writeCompletion(w, "ran it", nil, "stop")
	}))
	defer srv.Close()
	if err := oneSchemaProvider(d, srv.URL); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, "fake", srv.URL); err != nil {
		return err
	}
	r, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "run a plain command"})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if r.JSON200 == nil {
		if r.JSON502 != nil {
			return fmt.Errorf("the chat exchange failed: %s", r.JSON502.Error.Message)
		}
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	shellRow := 0
	for _, m := range r.JSON200.Messages {
		if m.Role == "tool" && m.ToolName != nil && *m.ToolName == "shell" {
			shellRow++
			if !strings.Contains(m.Content, "plain-in-chat") || strings.Contains(m.Content, "ward_use") {
				return fmt.Errorf("the chat's plain command did not run: %q", m.Content)
			}
		}
	}
	if noBash != 0 {
		return fmt.Errorf("%d chat request(s) without the bash tool", noBash)
	}
	if shellRow != 1 {
		return fmt.Errorf("the one engine's chat exchange: shell rows %d, want 1", shellRow)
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

// waitForProvider waits for the provider to be listed AT the given base
// URL: a listing of the same name from an earlier scenario (a dead fake
// model's port) is stale, not loaded.
func waitForProvider(ctx context.Context, d *Driver, provider, baseURL string) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		r, err := d.Raw.ListProviders(ctx)
		if err == nil && r.StatusCode == http.StatusOK {
			var body struct {
				Providers []struct {
					Name    string `json:"name"`
					BaseURL string `json:"base_url"`
				} `json:"providers"`
			}
			if json.NewDecoder(r.Body).Decode(&body) == nil {
				for _, p := range body.Providers {
					got := strings.TrimSuffix(p.BaseURL, "/")
					if p.Name == provider && (got == baseURL || got == baseURL+"/v1") {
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
	return fmt.Errorf("provider %q at %q was not listed within 15s", provider, baseURL)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// oneSchemaModel answers a request carrying a bash tool with a karta help
// call once, then a final answer; any other request (typed tools without
// bash, or none — an analysis call) with 500: the one engine offers
// exactly bash, always. It records every bash request's tool count.
type oneSchemaModel struct {
	mu         sync.Mutex
	toolCounts []int
	bashCalls  int
}

func (m *oneSchemaModel) snapshot() ([]int, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]int(nil), m.toolCounts...), m.bashCalls
}

func startOneSchemaModel() (*httptest.Server, *oneSchemaModel) {
	m := &oneSchemaModel{}
	help := map[string]any{"command": "karta help", "description": "List the verbs this run may use"}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		names := make([]string, 0, len(req.Tools))
		for _, tool := range req.Tools {
			names = append(names, tool.Function.Name)
		}
		expected := shellroute.Names()
		hasBash := slices.Equal(names, expected)
		m.mu.Lock()
		defer m.mu.Unlock()
		switch {
		case hasBash:
			m.toolCounts = append(m.toolCounts, len(req.Tools))
			m.bashCalls++
			if m.bashCalls == 1 {
				writeCompletion(w, "", []map[string]any{{"id": "call_help", "type": "function", "function": map[string]any{"name": expected[0], "arguments": mustJSON(help)}}}, "tool_calls")
				return
			}
			writeCompletion(w, "done: listed what I can use", nil, "stop")
		default: // typed tools without bash, or no tools (an analysis call): not this engine's request
			http.Error(w, "unexpected shell tool definitions", http.StatusInternalServerError)
		}
	})), m
}

// oneSchemaProvider writes a provider file the product loads (loopback).
func oneSchemaProvider(d *Driver, url string) error {
	if err := os.MkdirAll(filepath.Join(d.daemon.home, "config", "providers"), 0o755); err != nil {
		return err
	}
	yaml := "name: fake\ntype: openai-compatible\nbase_url: " + url + "/v1\napi_key: \"\"\n"
	return os.WriteFile(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml"), []byte(yaml), 0o644)
}

// scenarioChatOneSchema (24): the same proof on Quick Chat — the lean
// exchange offers exactly one tool definition and its karta help round is
// a tool row.
func scenarioChatOneSchema(ctx context.Context, d *Driver) error {
	defer func() { _ = os.Remove(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml")) }()
	srv, seen := startOneSchemaModel()
	defer srv.Close()
	if err := oneSchemaProvider(d, srv.URL); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, "fake", srv.URL); err != nil {
		return err
	}
	r, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "list what you can do"})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if r.JSON200 == nil {
		if r.JSON502 != nil {
			return fmt.Errorf("the chat exchange failed: %s", r.JSON502.Error.Message)
		}
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	state, err := d.Client.GetSessionStateWithResponse(ctx, "default")
	if err != nil {
		return fmt.Errorf("quick chat state: %w", err)
	}
	if state.JSON200 == nil || state.JSON200.Executions == nil {
		return fmt.Errorf("quick chat state is missing execution metadata: %s", status(state.HTTPResponse))
	}
	if !slices.ContainsFunc(*state.JSON200.Executions, func(execution c.SessionExecution) bool {
		return execution.Id == "exec-root-default" && execution.Status == "completed" && execution.FinishedAt != nil
	}) {
		return fmt.Errorf("quick chat state has no completed root after the final answer")
	}
	counts, bashCalls := seen.snapshot()
	if len(counts) == 0 {
		return fmt.Errorf("the one engine's chat exchange never reached the fake model with a bash tool")
	}
	for _, n := range counts {
		if n != len(shellroute.Names()) {
			return fmt.Errorf("the chat exchange offered %d tool definitions; expected %v", n, shellroute.Names())
		}
	}
	toolRows := 0
	for _, m := range r.JSON200.Messages {
		if m.Role == "tool" && m.ToolName != nil && *m.ToolName == shellroute.Names()[0] {
			toolRows++
			if !strings.Contains(m.Content, "Karta capabilities") {
				return fmt.Errorf("the bash tool row does not read as karta help's answer: %q", m.Content)
			}
			if !strings.Contains(m.Content, "skill list") || !strings.Contains(m.Content, "skill search") {
				return fmt.Errorf("quick chat help did not expose skill discovery: %q", m.Content)
			}

		}
	}
	if bashCalls < 2 || toolRows < 1 {
		return fmt.Errorf("the one-schema chat exchange did not complete its karta help round: %d bash requests, %d tool rows", bashCalls, toolRows)
	}
	return nil
}
