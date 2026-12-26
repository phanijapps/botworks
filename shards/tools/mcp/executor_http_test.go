package mcp_test

// A URL server (the streamable HTTP transport) in a run (41): the executor
// dials it as the probe does, manages it like a stdio server, keeps a
// URL's query out of every log and error, bounds the network's waits, and
// derives its identity from the endpoint without the query.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	zbotmcp "zbot/shard/tools/mcp"
	"zbot/zh/domain"
)

type echoIn struct {
	Text string `json:"text"`
}

// httpMCPServer is a streamable HTTP MCP server with one tool, `name`,
// answering "http:<text>"; `down` makes it refuse every request, and
// `seen` records the query of every request that reaches it.
func httpMCPServer(t *testing.T, name string, down *atomic.Bool, seen func(rawQuery string)) *httptest.Server {
	t.Helper()
	srv := sdk.NewServer(&sdk.Implementation{Name: "http-echo", Version: "0"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: name, Description: "echoes over HTTP"}, func(_ context.Context, _ *sdk.CallToolRequest, in echoIn) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "http:" + in.Text}}}, nil, nil
	})
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			seen(r.URL.RawQuery)
		}
		if down != nil && down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

// logs collects the executor's log lines.
type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logs) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

func toolNamed(tools []domain.Tool, name string) domain.Tool {
	for _, tl := range tools {
		if tl.Def().Name == name {
			return tl
		}
	}
	return nil
}

func mustTool(t *testing.T, tools []domain.Tool, name string) domain.Tool {
	t.Helper()
	tool := toolNamed(tools, name)
	if tool == nil {
		t.Fatalf("tool %q is not offered (tools: %v)", name, tools)
	}
	return tool
}

// closedEndpoint is a URL nothing listens on (a listener bound, then
// closed — no dependence on what a host does with port 1).
func closedEndpoint(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + ln.Addr().String() + "/mcp/?tavilyApiKey=SECRET123"
	_ = ln.Close()
	return url
}

// TestExecutorServesAStreamableHttpServer: a URL-only server starts, its
// tool is offered, and a call over it returns the tool's answer.
func TestExecutorServesAStreamableHttpServer(t *testing.T) {
	ts := httpMCPServer(t, "echo", nil, nil)
	exec := zbotmcp.NewExecutor(context.Background(), map[string]domain.MCPSpec{"web": {URL: ts.URL}}, func(string, ...any) {})
	exec.Refresh(context.Background())
	defer exec.Close()
	res := mustTool(t, exec.Tools(), "mcp_web_echo").Exec(context.Background(), `{"text":"hi"}`)
	if res.Err != nil || res.Output != "http:hi" {
		t.Fatalf("call over HTTP: %+v", res)
	}
}

// TestAServerWithNoTransportIsSkipped: a spec with neither a command nor
// a URL is ignored, silently.
func TestAServerWithNoTransportIsSkipped(t *testing.T) {
	var lg logs
	exec := zbotmcp.NewExecutor(context.Background(), map[string]domain.MCPSpec{"empty": {}}, lg.logf)
	exec.Refresh(context.Background())
	defer exec.Close()
	if n := len(exec.Tools()); n != 0 {
		t.Fatalf("tools = %d, want 0 for a transport-less spec", n)
	}
	if lg.all() != "" {
		t.Fatalf("a transport-less spec was logged: %s", lg.all())
	}
}

// TestDualTransportServerRunsOverItsCommand: a server with a command and
// a URL is dialled over its command; the URL is never contacted.
func TestDualTransportServerRunsOverItsCommand(t *testing.T) {
	bin := echoBin(t)
	var hits atomic.Int32
	srv := sdk.NewServer(&sdk.Implementation{Name: "never", Version: "0"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "never_tool"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{}, nil, nil
	})
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // every request counts, the handshake's too
		hits.Add(1)
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	exec := zbotmcp.NewExecutor(context.Background(), map[string]domain.MCPSpec{"both": {Command: bin, Args: []string{"2"}, URL: ts.URL}}, func(string, ...any) {})
	exec.Refresh(context.Background())
	defer exec.Close()
	if n := len(exec.Tools()); n != 2 { // the echo server's two, none of the URL's
		t.Fatalf("tools = %d, want the command's 2", n)
	}
	if hits.Load() != 0 {
		t.Fatalf("the URL was contacted %d time(s) for a dual-transport server", hits.Load())
	}
}

// TestAChangedEndpointRestartsAUrlServer: a changed endpoint is a new
// server — its tools replace the old ones.
func TestAChangedEndpointRestartsAUrlServer(t *testing.T) {
	a := httpMCPServer(t, "a_tool", nil, nil)
	b := httpMCPServer(t, "b_tool", nil, nil)
	url := a.URL
	exec := zbotmcp.NewExecutorFromSource(context.Background(), func() map[string]domain.MCPSpec { return map[string]domain.MCPSpec{"web": {URL: url}} }, func(string, ...any) {})
	exec.Refresh(context.Background())
	defer exec.Close()
	mustTool(t, exec.Tools(), "mcp_web_a_tool")
	url = b.URL
	exec.Refresh(context.Background())
	if toolNamed(exec.Tools(), "mcp_web_a_tool") != nil {
		t.Fatalf("the old endpoint's tool survived the change: %v", exec.Tools())
	}
	mustTool(t, exec.Tools(), "mcp_web_b_tool")
}

// TestARotatedKeyKeepsTheToolsIdentity: the query is not part of a URL
// server's identity — a rotated key keeps the tools' generation and does
// reach the server; a different endpoint does not keep it.
func TestARotatedKeyKeepsTheToolsIdentity(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	ts := httpMCPServer(t, "echo", nil, func(q string) { mu.Lock(); queries = append(queries, q); mu.Unlock() })
	url := ts.URL + "/?tavilyApiKey=ONE"
	exec := zbotmcp.NewExecutorFromSource(context.Background(), func() map[string]domain.MCPSpec { return map[string]domain.MCPSpec{"web": {URL: url}} }, func(string, ...any) {})
	exec.Refresh(context.Background())
	defer exec.Close()
	first := mustTool(t, exec.Tools(), "mcp_web_echo").Exec(context.Background(), `{"text":"one"}`)
	if first.Err != nil || first.MCPOrigin == nil {
		t.Fatalf("first call: %+v", first)
	}
	url = ts.URL + "/?tavilyApiKey=TWO"
	exec.Refresh(context.Background())
	second := mustTool(t, exec.Tools(), "mcp_web_echo").Exec(context.Background(), `{"text":"two"}`)
	if second.Err != nil || second.Output != "http:two" {
		t.Fatalf("the call after the key rotated: %+v", second)
	}
	if second.MCPOrigin.Generation != first.MCPOrigin.Generation {
		t.Fatal("a rotated key changed the tools' identity")
	}
	mu.Lock()
	rotated := strings.Contains(strings.Join(queries, " "), "tavilyApiKey=TWO")
	mu.Unlock()
	if !rotated {
		t.Fatal("the rotated key never reached the server")
	}
	other := httpMCPServer(t, "echo", nil, nil)
	url = other.URL + "/?tavilyApiKey=TWO"
	exec.Refresh(context.Background())
	third := mustTool(t, exec.Tools(), "mcp_web_echo").Exec(context.Background(), `{"text":"three"}`)
	if third.Err != nil || third.MCPOrigin.Generation == first.MCPOrigin.Generation {
		t.Fatalf("a different endpoint kept the tools' identity: %+v", third)
	}
}

// TestTheEndpointRedactor: every form an error echoes an endpoint in is
// scrubbed in one pass — short values never rewrite the text around
// them, bare tokens and userinfo go, a redirect that carried the query
// to another host loses it too.
func TestTheEndpointRedactor(t *testing.T) {
	for _, tc := range []struct{ url, in, want string }{
		{"http://127.0.0.1:9/mcp/?tavilyApiKey=SECRET123", `Post "http://127.0.0.1:9/mcp/?tavilyApiKey=SECRET123": dial tcp 127.0.0.1:9: connect: connection refused`, `Post "http://127.0.0.1:9/mcp/": dial tcp 127.0.0.1:9: connect: connection refused`},
		{"HTTP://Example.COM/mcp/?k=SECRET123", `Post "http://example.com/mcp/?k=SECRET123": EOF`, `Post "http://example.com/mcp/": EOF`},
		{"http://127.0.0.1:9/mcp/?v=1&tavilyApiKey=SECRET123", `Post "http://127.0.0.1:9/mcp/?v=1&tavilyApiKey=SECRET123": x 127.0.0.1`, `Post "http://127.0.0.1:9/mcp/": x 127.0.0.1`},
		{"http://user:pwSECRET@mcp.example/mcp/?BARE_TOKEN", `Post "http://user:pwSECRET@mcp.example/mcp/?BARE_TOKEN": redirected to https://other.example/x?BARE_TOKEN as user:pwSECRET@`, `Post "http://mcp.example/mcp/": redirected to https://other.example/x as `},
		{"http://127.0.0.1:9/mcp/?mode=a&v=e", `connect http://127.0.0.1:9/mcp/?mode=a&v=e failed`, `connect http://127.0.0.1:9/mcp/ failed`},
		{"http://127.0.0.1:9/mcp?key%3Dvalue", `Get "http://127.0.0.1:9/mcp?key%3Dvalue": timeout`, `Get "http://127.0.0.1:9/mcp": timeout`},
		{"http://127.0.0.1:9/mcp", `Post "http://127.0.0.1:9/mcp": 302 to https://auth.example/login?next=/mcp`, `Post "http://127.0.0.1:9/mcp": 302 to https://auth.example/login?next=/mcp`}, // no query: other URLs keep theirs
		{"http://127.0.0.1:9/mcp/?v=%31%32&k=SECRET123", `Post "http://127.0.0.1:9/mcp/?v=%31%32&k=SECRET123": x 127.0.0.1`, `Post "http://127.0.0.1:9/mcp/": x 127.0.0.1`},                    // a short value, percent-encoded, keeps the floor
		{"http://127.0.0.1:9/mcp/?k=SECRET123\"x", `Post "http://127.0.0.1:9/mcp/?k=SECRET123\"x": EOF`, `Post "<url>": EOF`},                                                                  // quoted by %q: the whole URL goes
	} {
		err := errors.New(tc.in)
		got := zbotmcp.ScrubEndpoint(domain.MCPSpec{URL: tc.url}, err).Error()
		if got != tc.want {
			t.Fatalf("%s:\n got %q\nwant %q", tc.url, got, tc.want)
		}
	}
	// a command-dialled server's error is never touched, whatever its URL holds
	raw := errors.New(`spawn "x?v=1": not found`)
	if got := zbotmcp.ScrubEndpoint(domain.MCPSpec{Command: "x", URL: "http://h/?v=1"}, raw); !errors.Is(got, raw) || got.Error() != raw.Error() {
		t.Fatalf("a stdio server's error was rewritten: %v", got)
	}
}

// TestAUrlSecretNeverReachesALogOrAnError: a URL with a credential in its
// query — on a re-dial the call path makes, and on a start Refresh makes
// — fails without the query reaching the error the model reads or the log.
func TestAUrlSecretNeverReachesALogOrAnError(t *testing.T) {
	// the call path's re-dial: the session dropped by a failed call (no backoff armed), the endpoint now dead
	var down atomic.Bool
	ts := httpMCPServer(t, "echo", &down, nil)
	var lg logs
	url := ts.URL
	exec := zbotmcp.NewExecutorFromSource(context.Background(), func() map[string]domain.MCPSpec { return map[string]domain.MCPSpec{"web": {URL: url}} }, lg.logf)
	exec.Refresh(context.Background())
	defer exec.Close()
	tool := mustTool(t, exec.Tools(), "mcp_web_echo")
	down.Store(true)
	if res := tool.Exec(context.Background(), `{"text":"x"}`); res.Err == nil {
		t.Fatal("a call to a down server succeeded")
	}
	dead := closedEndpoint(t)
	url = dead
	res := tool.Exec(context.Background(), `{"text":"y"}`) // re-dials the dead endpoint: a typed failure carrying the connect error
	if res.Err == nil || !strings.Contains(res.Err.Error(), "connect:") || !strings.Contains(res.Err.Error(), "unavailable") {
		t.Fatalf("the re-dial of a dead endpoint: %+v", res)
	}
	// the start path's failure and its log line
	down.Store(false)
	url = ts.URL + "/?tavilyApiKey=SECRET123"
	exec.Refresh(context.Background()) // back up, with the key
	down.Store(true)
	_ = mustTool(t, exec.Tools(), "mcp_web_echo").Exec(context.Background(), `{"text":"z"}`) // drops the session
	down.Store(false)
	exec.Refresh(context.Background()) // re-dials with the key: live again
	url = closedEndpoint(t)
	exec.Refresh(context.Background()) // the start fails; the log names the server, never the key
	for _, text := range []string{res.Err.Error(), lg.all()} {
		if strings.Contains(text, "SECRET123") || strings.Contains(text, "tavilyApiKey") {
			t.Fatalf("the query reached an error or the log: %v / %s", res.Err, lg.all())
		}
	}
	if !strings.Contains(lg.all(), `server "web" failed to start`) {
		t.Fatalf("the start failure was not logged: %s", lg.all())
	}
	var failure *zbotmcp.ExecFailure
	if !errors.As(res.Err, &failure) || failure.Server != "web" {
		t.Fatalf("the failure is not the server's typed one: %+v", res.Err)
	}
	if toolNamed(exec.Tools(), "mcp_web_echo") != nil {
		t.Fatal("a dead endpoint still offers tools")
	}
}

// TestADeadUrlServerRedialsOnTheNextCall: a URL server that goes away and
// comes back is re-dialled by the next call, on the same endpoint, with
// no restart of the daemon.
func TestADeadUrlServerRedialsOnTheNextCall(t *testing.T) {
	var down atomic.Bool
	ts := httpMCPServer(t, "echo", &down, nil)
	exec := zbotmcp.NewExecutor(context.Background(), map[string]domain.MCPSpec{"web": {URL: ts.URL}}, func(string, ...any) {})
	exec.Refresh(context.Background())
	defer exec.Close()
	tool := mustTool(t, exec.Tools(), "mcp_web_echo")
	down.Store(true)
	if res := tool.Exec(context.Background(), `{"text":"down"}`); res.Err == nil {
		t.Fatal("a call while the server was down succeeded")
	}
	down.Store(false)
	if res := tool.Exec(context.Background(), `{"text":"back"}`); res.Err != nil || res.Output != "http:back" {
		t.Fatalf("the call after the server came back: %+v", res)
	}
}

// TestAStallingUrlServerDoesNotHoldTheStart: a URL server that accepts
// the connection and never answers cannot hold a start (review round 1,
// P1-3). A stalling handshake POST is bounded by the start's own context
// (the SDK passes it on those requests) and by the dial's bound; the
// standalone SSE GET the SDK would open on a DETACHED context is not
// opened at all for a URL server — the second half shows the start
// completing while only that GET would stall.
func TestAStallingUrlServerDoesNotHoldTheStart(t *testing.T) {
	t.Cleanup(zbotmcp.SetURLTimeouts(300*time.Millisecond, 300*time.Millisecond))
	release := make(chan struct{})
	var servePost atomic.Bool // false: nothing answers; true: the handshake's POSTs answer, only the GET stalls
	srv := sdk.NewServer(&sdk.Implementation{Name: "http-echo", Version: "0"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "echo"}, func(context.Context, *sdk.CallToolRequest, echoIn) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "http:" + ""}}}, nil, nil
	})
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !servePost.Load() || r.Method == http.MethodGet {
			<-release // never answers: the handshake's POST, or the standalone SSE GET a stream would need
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close) // cleanups run last-registered first: the handlers are released, the connections closed, then the server waits
	t.Cleanup(ts.CloseClientConnections)
	t.Cleanup(func() { close(release) })
	var lg logs
	exec := zbotmcp.NewExecutor(context.Background(), map[string]domain.MCPSpec{"web": {URL: ts.URL}}, lg.logf)
	defer exec.Close()
	began := time.Now()
	exec.Refresh(context.Background())
	took := time.Since(began)
	if took > 5*time.Second {
		t.Fatalf("a stalling endpoint held the start for %s", took)
	}
	if len(exec.Tools()) != 0 || !strings.Contains(lg.all(), `server "web" failed to start`) {
		t.Fatalf("a stalling server: tools %d, log %q", len(exec.Tools()), lg.all())
	}
	// the handshake answers and only the standalone GET would stall: a URL server opens none, so a start completes and offers the tool (a fresh executor: the first's entry sits in its backoff)
	exec.Close()
	servePost.Store(true)
	fresh := zbotmcp.NewExecutor(context.Background(), map[string]domain.MCPSpec{"web": {URL: ts.URL}}, lg.logf)
	defer fresh.Close()
	exec = fresh
	began = time.Now()
	exec.Refresh(context.Background())
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("a stalling standalone stream held the start for %s", took)
	}
	mustTool(t, exec.Tools(), "mcp_web_echo")
}

// TestWithCapabilitiesAcceptsAUrlServer (41): a URL server's tools bind
// like a stdio server's — the liveness check asks for a transport, not a
// command.
func TestWithCapabilitiesAcceptsAUrlServer(t *testing.T) {
	ts := httpMCPServer(t, "echo", nil, nil)
	specs := map[string]domain.MCPSpec{"web": {URL: ts.URL}}
	exec := zbotmcp.NewExecutor(context.Background(), specs, func(string, ...any) {})
	exec.Refresh(context.Background())
	defer exec.Close()
	res := mustTool(t, exec.Tools(), "mcp_web_echo").Exec(context.Background(), `{"text":"bind"}`)
	if res.Err != nil || res.MCPOrigin == nil {
		t.Fatalf("the call: %+v", res)
	}
	bound := false
	if err := exec.WithCapabilities(specs, []domain.MCPOrigin{*res.MCPOrigin}, func() error { bound = true; return nil }); err != nil {
		t.Fatalf("a URL server's tool did not bind: %v", err)
	}
	if !bound {
		t.Fatal("bind never ran")
	}
}

// TestASlowUrlToolCallKeepsItsWholeDeadline: the dial's bound is not the
// call's — a URL server's tool that takes longer than a dial to answer
// still gets its call's whole deadline (review round 2, P1-1: a ten-second
// first-byte bound would cut off every slow hosted search).
func TestASlowUrlToolCallKeepsItsWholeDeadline(t *testing.T) {
	srv := sdk.NewServer(&sdk.Implementation{Name: "slow", Version: "0"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "echo"}, func(ctx context.Context, _ *sdk.CallToolRequest, in echoIn) (*sdk.CallToolResult, any, error) {
		select {
		case <-time.After(600 * time.Millisecond):
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "http:" + in.Text}}}, nil, nil
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	t.Cleanup(ts.Close)
	t.Cleanup(zbotmcp.SetURLTimeouts(200*time.Millisecond, 5*time.Second)) // a short dial, a long first-byte wait
	exec := zbotmcp.NewExecutor(context.Background(), map[string]domain.MCPSpec{"web": {URL: ts.URL}}, func(string, ...any) {})
	exec.Refresh(context.Background())
	defer exec.Close()
	if res := mustTool(t, exec.Tools(), "mcp_web_echo").Exec(context.Background(), `{"text":"slow"}`); res.Err != nil || res.Output != "http:slow" {
		t.Fatalf("a slow URL tool call: %+v", res)
	}
}
