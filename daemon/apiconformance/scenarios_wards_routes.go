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

// scenarioWardsLeaveAndDelete (30, reviewer round 2): the two ward routes
// the retired engine's droppers served, end to end on the product — a
// session that entered a ward through `karta ward use` leaves it (204,
// the binding gone), and deleting the ward removes its directory (204).
// The run that binds the session is scripted: one `karta ward use`, then
// the answer.
func scenarioWardsLeaveAndDelete(ctx context.Context, d *Driver) error {
	const ward = "leave-and-delete"
	// A ward is a directory in the vault (the daemon reads it per request);
	// the suite makes it, as session.warden-marker does.
	if err := os.MkdirAll(filepath.Join(d.daemon.VaultRoot(), ward), 0o755); err != nil {
		return fmt.Errorf("create the ward directory: %w", err)
	}
	if w, err := d.Client.EnsureWardenWithResponse(ctx, ward, func(_ context.Context, req *http.Request) error {
		req.Header.Set("Content-Type", "application/json")
		return nil
	}); err != nil || w.JSON201 == nil {
		return fmt.Errorf("ensure the ward: %w (status %s)", err, status(w.HTTPResponse))
	}
	providerFile := filepath.Join(d.daemon.home, "config", "providers", "fake.yaml")
	defer func() { _ = os.Remove(providerFile) }()
	step := 0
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
		if !hasBash { // the one engine always offers bash
			http.Error(w, "a request without the bash tool", http.StatusInternalServerError)
			return
		}
		step++
		switch step {
		case 1:
			writeCompletion(w, "", []map[string]any{{"id": "call_use", "type": "function", "function": map[string]any{"name": "bash",
				"arguments": mustJSON(map[string]string{"command": "karta ward use " + ward, "description": "Enter the ward"})}}}, "tool_calls")
		case 3: // the run after leaving: a plain command, to see where it runs
			writeCompletion(w, "", []map[string]any{{"id": "call_pwd", "type": "function", "function": map[string]any{"name": "bash",
				"arguments": mustJSON(map[string]string{"command": "pwd", "description": "Where this runs"})}}}, "tool_calls")
		default:
			writeCompletion(w, "done", nil, "stop")
		}
	}))
	defer srv.Close()
	if err := os.MkdirAll(filepath.Dir(providerFile), 0o755); err != nil {
		return err
	}
	yaml := "name: fake\ntype: openai-compatible\nbase_url: " + srv.URL + "/v1\napi_key: \"\"\n"
	if err := os.WriteFile(providerFile, []byte(yaml), 0o644); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, "fake", srv.URL); err != nil {
		return err
	}
	title := "leave and delete"
	created, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil || created.JSON201 == nil {
		return fmt.Errorf("create session: %w (status %s)", err, status(created.HTTPResponse))
	}
	sid := created.JSON201.Id
	r, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "goal: enter the ward " + ward, SessionId: &sid})
	if err != nil || r.JSON200 == nil {
		return fmt.Errorf("send: %w (status %s)", err, status(r.HTTPResponse))
	}
	if step < 2 {
		return fmt.Errorf("the scripted run did not reach the ward: %d model calls", step)
	}
	in, err := d.Client.GetSessionWithResponse(ctx, sid)
	if err != nil || in.JSON200 == nil || in.JSON200.Ward == nil || *in.JSON200.Ward != ward {
		return fmt.Errorf("the session is not bound to %q: %w %+v", ward, err, in.JSON200)
	}
	left, err := d.Client.LeaveWard(ctx, sid, func(_ context.Context, req *http.Request) error {
		req.Header.Set("Content-Type", "application/json")
		return nil
	})
	if err != nil {
		return fmt.Errorf("leave: %w", err)
	}
	_ = left.Body.Close()
	if left.StatusCode != http.StatusNoContent {
		return fmt.Errorf("leave-ward: status %s (want 204)", left.Status)
	}
	after, err := d.Client.GetSessionWithResponse(ctx, sid)
	if err != nil || after.JSON200 == nil || after.JSON200.Ward != nil {
		return fmt.Errorf("the session is still bound after leaving: %w %+v", err, after.JSON200)
	}
	// the host must have forgotten the ward too: the next plain command
	// runs in the session's run directory, not in the left ward
	again, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "goal: where am I", SessionId: &sid})
	if err != nil || again.JSON200 == nil {
		return fmt.Errorf("send again: %w (status %s)", err, status(again.HTTPResponse))
	}
	where := ""
	for _, m := range again.JSON200.Messages {
		if m.Role == "tool" && m.ToolName != nil && *m.ToolName == "shell" {
			where = m.Content
		}
	}
	if !strings.Contains(where, string(filepath.Separator)+"runs"+string(filepath.Separator)) || strings.Contains(where, ward) {
		return fmt.Errorf("after leaving, a plain command still runs in the ward: %q", where)
	}
	deleted, err := d.Client.DeleteWard(ctx, ward)
	if err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	_ = deleted.Body.Close()
	if deleted.StatusCode != http.StatusNoContent {
		return fmt.Errorf("DELETE /api/wards/%s: status %s (want 204)", ward, deleted.Status)
	}
	if _, err := os.Stat(filepath.Join(d.daemon.VaultRoot(), ward)); !os.IsNotExist(err) {
		return fmt.Errorf("the ward's directory is still there: %w", err)
	}
	return nil
}
