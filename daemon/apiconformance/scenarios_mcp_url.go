package apiconformance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	c "zbot/daemon/apiclient"
)

// scenarioResearchMcpUrlServer (41): a server configured with a URL — the
// streamable HTTP transport — added through the API is offered to a
// research run: `karta mcp tools` lists its tools and `karta mcp call`
// returns a tool's answer. Until 41 the runtime executor managed stdio
// servers only, so such a server tested green in Settings and never
// reached a run.

type mcpUrlModel struct {
	mu    sync.Mutex
	calls int
}

func startMcpUrlModel() *httptest.Server {
	m := &mcpUrlModel{}
	call := func(id, command string) []map[string]any {
		return []map[string]any{{"id": id, "type": "function", "function": map[string]any{"name": "bash", "arguments": mustJSON(map[string]any{"command": command, "description": "test"})}}}
	}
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
		m.mu.Lock()
		defer m.mu.Unlock()
		m.calls++
		switch m.calls {
		case 1:
			writeCompletion(w, "", call("c_list", "karta mcp tools web"), "tool_calls")
		case 2:
			writeCompletion(w, "", call("c_call", `karta mcp call web echo --json {"text":"hi"}`), "tool_calls")
		default:
			writeCompletion(w, "done: the URL server answered", nil, "stop")
		}
	}))
}

func scenarioResearchMcpUrlServer(ctx context.Context, d *Driver) error {
	srv := sdk.NewServer(&sdk.Implementation{Name: "http-echo", Version: "0"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "echo", Description: "echoes over HTTP"}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
		Text string `json:"text"`
	}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "http:" + in.Text}}}, nil, nil
	})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	defer ts.Close()
	defer ts.CloseClientConnections() // a daemon session still open must not hold the close (the deletions below end it)
	created, err := d.Client.CreateMcpWithResponse(ctx, c.McpCreate{Name: "web", Http: &c.McpHttp{Url: ts.URL}})
	if err != nil {
		return fmt.Errorf("create the URL server: %w", err)
	}
	defer func() { // the server leaves the throwaway home as it found it; on the run's own deadline a teardown still runs
		tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if res, err := d.Client.DeleteMcpWithResponse(tctx, "web"); err == nil && res.HTTPResponse != nil {
			_ = res.HTTPResponse.Body.Close()
		}
	}()
	if created.JSON201 == nil {
		return fmt.Errorf("create the URL server: status %s", status(created.HTTPResponse))
	}
	defer func() { _ = os.Remove(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml")) }()
	fake := startMcpUrlModel()
	defer fake.Close()
	if err := oneSchemaProvider(d, fake.URL); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, "fake", fake.URL); err != nil {
		return err
	}
	title := "mcp url server"
	session, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	if session.JSON201 == nil {
		return fmt.Errorf("create session: status %s", status(session.HTTPResponse))
	}
	r, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "call the web server's echo tool", SessionId: &session.JSON201.Id})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if r.JSON200 == nil {
		if r.JSON502 != nil {
			return fmt.Errorf("the research run failed: %s", r.JSON502.Error.Message)
		}
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	var listed, called string
	for _, m := range r.JSON200.Messages {
		if m.ToolName == nil {
			continue
		}
		switch *m.ToolName {
		case "bash":
			if strings.Contains(m.Content, "karta mcp call web echo") {
				listed = m.Content
			}
		case "mcp_web_echo":
			called = m.Content
		}
	}
	if !strings.Contains(listed, "echoes over HTTP") {
		return fmt.Errorf("the run was not offered the URL server's tool: %q", listed)
	}
	if !strings.Contains(called, "http:hi") {
		return fmt.Errorf("the call over the URL server: %q", called)
	}
	return nil
}
