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

	c "zbot/daemon/apiclient"
)

// scenarioAgentsCRUD verifies contract-first YAML agent CRUD (create, list,
// get, full-replace patch, empty tools:[]/mcps:[] preservation, conflict 409,
// delete) against both zbotd and agent-jk with zero provider or vault deps.
func scenarioAgentsCRUD(ctx context.Context, d *Driver) error {
	name := "conf-agent"
	defer func() {
		if _, err := d.Client.DeleteAgentWithResponse(ctx, name); err != nil {
			_ = err
		}
	}()

	desc := "Conformance agent"
	prompt := "Line one.\nLine two.\n"
	emptyTools := []string{}
	emptyMCPs := []string{}
	steps := 14
	created, err := d.Client.CreateAgentWithResponse(ctx, c.AgentCreate{
		Name:         name,
		Description:  &desc,
		SystemPrompt: &prompt,
		Tools:        &emptyTools,
		Mcps:         &emptyMCPs,
		MaxSteps:     &steps,
	})
	if err != nil {
		return fmt.Errorf("create agent: %w", err)
	}
	if created.JSON201 == nil {
		return fmt.Errorf("create agent: status %s body %s", status(created.HTTPResponse), string(created.Body))
	}
	if created.JSON201.Tools == nil || len(*created.JSON201.Tools) != 0 {
		return fmt.Errorf("create agent dropped explicit tools: []: %+v", created.JSON201.Tools)
	}
	if created.JSON201.Mcps == nil || len(*created.JSON201.Mcps) != 0 {
		return fmt.Errorf("create agent dropped explicit mcps: []: %+v", created.JSON201.Mcps)
	}

	dup, err := d.Client.CreateAgentWithResponse(ctx, c.AgentCreate{Name: name})
	if err != nil {
		return fmt.Errorf("duplicate create: %w", err)
	}
	if dup.HTTPResponse.StatusCode != http.StatusConflict || dup.JSON409 == nil || dup.JSON409.Code != "duplicate_name" {
		return fmt.Errorf("duplicate create: want 409 duplicate_name, got %s %s", status(dup.HTTPResponse), string(dup.Body))
	}

	// System agent delete -> 409 system_agent.
	sysDel, err := d.Client.DeleteAgentWithResponse(ctx, "intent-analyst")
	if err != nil {
		return fmt.Errorf("system agent delete: %w", err)
	}
	if sysDel.HTTPResponse.StatusCode != http.StatusConflict || sysDel.JSON409 == nil || sysDel.JSON409.Code != "system_agent" {
		return fmt.Errorf("system agent delete: want 409 system_agent, got %s %s", status(sysDel.HTTPResponse), string(sysDel.Body))
	}

	listed, err := d.Client.ListAgentsWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("list agents: %w", err)
	}
	if listed.JSON200 == nil {
		return fmt.Errorf("list agents: status %s", status(listed.HTTPResponse))
	}
	found := false
	for _, ag := range listed.JSON200.Agents {
		if ag.Name == name {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("list agents omitted newly created %q", name)
	}

	got, err := d.Client.GetAgentWithResponse(ctx, name)
	if err != nil {
		return fmt.Errorf("get agent: %w", err)
	}
	if got.JSON200 == nil {
		return fmt.Errorf("get agent: status %s", status(got.HTTPResponse))
	}
	if got.JSON200.SystemPrompt != prompt {
		return fmt.Errorf("get agent system_prompt = %q, want %q", got.JSON200.SystemPrompt, prompt)
	}

	newDesc := "Updated conformance agent"
	newPrompt := "Updated prompt."
	updated, err := d.Client.UpdateAgentWithResponse(ctx, name, c.AgentUpdate{
		Description:  &newDesc,
		SystemPrompt: &newPrompt,
	})
	if err != nil {
		return fmt.Errorf("update agent: %w", err)
	}
	if updated.JSON200 == nil {
		return fmt.Errorf("update agent: status %s", status(updated.HTTPResponse))
	}
	if updated.JSON200.Description == nil || *updated.JSON200.Description != newDesc || updated.JSON200.SystemPrompt != newPrompt {
		return fmt.Errorf("update mismatch: %+v", updated.JSON200)
	}

	del, err := d.Client.DeleteAgentWithResponse(ctx, name)
	if err != nil {
		return fmt.Errorf("delete agent: %w", err)
	}
	if del.HTTPResponse.StatusCode != http.StatusNoContent {
		return fmt.Errorf("delete agent: status %s", status(del.HTTPResponse))
	}
	after, err := d.Client.GetAgentWithResponse(ctx, name)
	if err != nil {
		return fmt.Errorf("get after delete: %w", err)
	}
	if after.HTTPResponse.StatusCode != http.StatusNotFound {
		return fmt.Errorf("get after delete: want 404, got %s", status(after.HTTPResponse))
	}
	return nil
}

// scenarioAgentsDollarLifecycle proves end-to-end against the product binary:
// POST /api/agents creates a ward agent; a named ward chat runs it through
// the loopback model, and direct commands in Quick Chat are refused.
func scenarioAgentsDollarLifecycle(ctx context.Context, d *Driver) error {
	defer func() { _ = os.Remove(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml")) }()
	name := "conf-ward-agent"
	defer func() {
		if _, err := d.Client.DeleteAgentWithResponse(ctx, name); err != nil {
			_ = err
		}
	}()

	ward := "agent-lifecycle"
	if err := os.Mkdir(filepath.Join(d.daemon.root, "vault", ward), 0o700); err != nil {
		return err
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			if _, werr := w.Write([]byte(`{"object":"list","data":[{"id":"m","object":"model","context_length":128000}]}`)); werr != nil {
				return
			}
			return
		}
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if derr := json.NewDecoder(r.Body).Decode(&req); derr != nil {
			http.Error(w, derr.Error(), http.StatusBadRequest)
			return
		}
		lastUser := -1
		for i, m := range req.Messages {
			if m.Role == "user" {
				lastUser = i
			}
		}
		var toolOut string
		for i := lastUser + 1; i < len(req.Messages); i++ {
			if req.Messages[i].Role == "tool" {
				toolOut = req.Messages[i].Content
			}
		}
		var msg map[string]any
		finish := "stop"
		if toolOut == "" {
			finish = "tool_calls"
			msg = map[string]any{
				"role": "assistant", "content": "",
				"tool_calls": []map[string]any{{
					"id": "tc-1", "type": "function",
					"function": map[string]any{"name": "bash", "arguments": `{"command":"pwd","description":"print agent folder"}`},
				}},
			}
		} else {
			msg = map[string]any{"role": "assistant", "content": "FOLDER_VERIFIED " + strings.TrimSpace(toolOut)}
		}
		if eerr := json.NewEncoder(w).Encode(map[string]any{
			"id": "c1", "object": "chat.completion", "model": "m",
			"choices": []map[string]any{{"index": 0, "message": msg, "finish_reason": finish}},
			"usage":   map[string]any{"prompt_tokens": 20, "completion_tokens": 10, "total_tokens": 30},
		}); eerr != nil {
			return
		}
	}))
	defer srv.Close()

	if err := oneSchemaProvider(d, srv.URL); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, "fake", srv.URL); err != nil {
		return err
	}

	prompt := "Check this ward."
	typ := c.AgentType("ward")
	created, err := d.Client.CreateAgentWithResponse(ctx, c.AgentCreate{
		Name: name,
		Type: &typ, Ward: &ward,
		SystemPrompt: &prompt,
	})
	if err != nil {
		return fmt.Errorf("create ward agent: %w", err)
	}
	if created.JSON201 == nil {
		return fmt.Errorf("create ward agent: status %s %s", status(created.HTTPResponse), string(created.Body))
	}

	refused, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "$" + name + " check pwd"})
	if err != nil {
		return fmt.Errorf("refuse direct command in Quick Chat: %w", err)
	}
	if refused.StatusCode() != http.StatusBadRequest {
		return fmt.Errorf("direct command in Quick Chat was not refused: %s", status(refused.HTTPResponse))
	}
	createdSession, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Agent: &name})
	if err != nil {
		return fmt.Errorf("create ward session: %w", err)
	}
	if createdSession.JSON201 == nil {
		return fmt.Errorf("create ward session: %s", status(createdSession.HTTPResponse))
	}
	if createdSession.JSON201.Ward == nil || *createdSession.JSON201.Ward != ward {
		return fmt.Errorf("wrong ward association: %+v", createdSession.JSON201)
	}
	sessionID := string(createdSession.JSON201.Id)
	sendRes, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{
		Model: "fake/m", SessionId: &sessionID,
		Text: "$" + name + " check pwd",
	})
	if err != nil {
		return fmt.Errorf("send $%s: %w", name, err)
	}
	if sendRes.JSON200 == nil {
		return fmt.Errorf("send $%s: status %s %s", name, status(sendRes.HTTPResponse), string(sendRes.Body))
	}
	matched := false
	for _, m := range sendRes.JSON200.Messages {
		if strings.Contains(m.Content, "FOLDER_VERIFIED") && m.Agent != nil && *m.Agent == name {
			matched = true
			break
		}
	}
	if !matched {
		return fmt.Errorf("ward agent %q did not run: %+v", name, sendRes.JSON200.Messages)
	}

	// Explicitly delete the agent and verify subsequent $<agent> fails cleanly.
	delRes, err := d.Client.DeleteAgentWithResponse(ctx, name)
	if err != nil {
		return fmt.Errorf("delete folder agent: %w", err)
	}
	if delRes.HTTPResponse.StatusCode != http.StatusNoContent {
		return fmt.Errorf("delete folder agent: want 204, got %s", status(delRes.HTTPResponse))
	}
	afterDel, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{
		Model: "fake/m", SessionId: &sessionID,
		Text: "$" + name + " should fail",
	})
	if err != nil {
		return fmt.Errorf("post-delete send: %w", err)
	}
	if afterDel.HTTPResponse.StatusCode == http.StatusOK && (afterDel.JSON200 == nil || afterDel.JSON200.Error == nil) {
		return fmt.Errorf("post-delete $%s unexpectedly succeeded: %+v", name, afterDel.JSON200)
	}
	return nil
}
