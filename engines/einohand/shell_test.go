package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// scriptShell stands in for the product's ward shell in the engine's tests
// (the engine may not import the product): it reads the run's identity and
// bridge from the call's context, writes a `karta` shim first on PATH, and
// runs the command with bash — the product's ShellTool does the same with
// its scrubbed env and bounds (tested in agent-jk/wardtools).
type scriptShell struct {
	mu     sync.Mutex
	cwds   []string
	envs   []string
	calls  int
	prefix string // echoed before the command's output
}

func (s *scriptShell) Name() string { return ShellInner }

func (s *scriptShell) Def() domain.Def {
	return domain.Def{Name: ShellInner, Description: "run a bash command", ParamsJSON: `{"type":"object","properties":{"command":{"type":"string"},"timeout_seconds":{"type":"integer"}},"required":["command"]}`}
}
func (s *scriptShell) Exec(ctx context.Context, argsJSON string) domain.Result {
	var args struct {
		Command        string `json:"command"`
		TimeoutSeconds *int   `json:"timeout_seconds"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || strings.TrimSpace(args.Command) == "" {
		return domain.Result{Err: fmt.Errorf("shell: bad arguments")}
	}
	scope, _ := domain.RunScopeFrom(ctx)
	bridge, hasBridge := domain.RunBridgeFrom(ctx)
	// the run's directory is the bridge's; a plane's call (no bridge) uses
	// a directory of its own — the product's tool uses the run directory
	dir := filepath.Join(os.TempDir(), "karta-plane-"+scope.SessionID)
	if hasBridge {
		dir = filepath.Dir(bridge.Socket)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return domain.Result{Err: err}
	}
	env := append(os.Environ(), "KARTA_SESSION="+scope.SessionID)
	if hasBridge { // the product writes the shim only with a bridge, as here
		bin := filepath.Join(dir, "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			return domain.Result{Err: err}
		}
		shim := filepath.Join(bin, "karta")
		if _, err := os.Stat(shim); err != nil {
			if err := os.WriteFile(shim, []byte(testShim), 0o755); err != nil {
				return domain.Result{Err: err}
			}
		}
		env = append(env, "PATH="+bin+":"+os.Getenv("PATH"), "KARTA_SOCKET="+bridge.Socket, "KARTA_STEP="+bridge.StepID)
	}
	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "bash", "-lc", args.Command)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	status := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		status = ee.ExitCode()
	} else if err != nil {
		return domain.Result{Err: err}
	}
	s.mu.Lock()
	s.calls++
	s.cwds = append(s.cwds, scope.SessionID)
	s.envs = append(s.envs, "KARTA_SOCKET="+bridge.Socket)
	s.mu.Unlock()
	return domain.Result{Output: s.prefix + fmt.Sprintf("exit status %d\n", status) + string(out)}
}

// testShim is the stand-in for the product binary's `__karta` mode: dial the
// run's socket, send the words (resolving `--json -` and `--json @file`
// first), print the reply, exit with its code.
const testShim = `#!/usr/bin/env python3
import json, os, socket, sys
args, i = [], 0
while i < len(sys.argv) - 1:
    a = sys.argv[i + 1]
    if a == "--json" and i + 2 <= len(sys.argv) - 1:
        v = sys.argv[i + 2]; i += 2
        if v == "-":
            v = sys.stdin.read()
        elif v.startswith("@"):
            v = open(v[1:]).read()
        args += ["--json", v]; continue
    args.append(a); i += 1
try:
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.connect(os.environ["KARTA_SOCKET"])
    s.sendall(json.dumps({"argv": args, "cwd": os.getcwd(), "step_id": os.environ.get("KARTA_STEP", "")}).encode())
    r = json.loads(s.makefile().read())
except OSError:
    sys.stderr.write("[run_ended] the run has ended"); sys.exit(4)
sys.stdout.write(r["stdout"]); sys.stderr.write(r["stderr"]); sys.exit(r["code"])
`

func shellRun(t *testing.T, sh *scriptShell, tools []domain.Tool, hooks *fakeHooks, script string) (*harness, string) {
	t.Helper()
	h := newHarness(t,
		scriptStep{calls: []schema.ToolCall{{ID: "sh1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(script)}}}},
		scriptStep{text: "done"})
	h.tools = append([]domain.Tool{sh}, tools...)
	h.hooks = hooks
	// a short base: a Unix socket path is bounded, and these session ids
	// are long (the product's run dirs fit; the engine's fallback covers
	// the rest)
	base, err := os.MkdirTemp("", "kd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	h.runDir = func(sessionID string) string { return filepath.Join(base, "runs", sessionID) }
	ch, err := h.run(context.Background(), "do it")
	if err != nil {
		t.Fatal(err)
	}
	var out string
	for ev := range ch {
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && ev.ToolCall.Tool == ShellInner {
			out = ev.ToolCall.Output
		}
	}
	return h, out
}

// TestPlainCommandRuns (20): a plain command is the `shell` capability's
// call — it runs in the run's directory (no ward entered), the row and the
// frame carry `shell`, and no ward_required refusal exists.
func TestPlainCommandRuns(t *testing.T) {
	sh := &scriptShell{}
	h, out := shellRun(t, sh, nil, &fakeHooks{}, "pwd > where.txt; cat where.txt; echo made-it > note.txt; ls note.txt")
	if !strings.Contains(out, "note.txt") || !strings.Contains(out, "exit status 0") {
		t.Fatalf("the plain command did not run:\n%s", out)
	}
	rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
	var toolRow *store.Message
	for i := range rows {
		if rows[i].Role == "tool" {
			toolRow = &rows[i]
		}
	}
	if toolRow == nil || toolRow.ToolName != ShellInner || strings.Contains(toolRow.Content, "ward_required") {
		t.Fatalf("tool row = %+v", toolRow)
	}
	if len(sh.cwds) != 1 {
		t.Fatalf("shell calls = %d", len(sh.cwds))
	}
	// the run's directory is the session's own
	want := filepath.Join(filepath.Dir(h.runDir("x")), "s-"+t.Name())
	if b, err := os.ReadFile(filepath.Join(want, "note.txt")); err != nil || strings.TrimSpace(string(b)) != "made-it" {
		t.Fatalf("the command did not run in the run's directory %s: %v %q", want, err, b)
	}
}

// TestPlainCommandWithoutTheCapability (20): a product without a shell
// refuses a plain command as not_offered naming `shell` — never ward_required.
func TestPlainCommandWithoutTheCapability(t *testing.T) {
	h := newHarness(t,
		scriptStep{calls: []schema.ToolCall{{ID: "p", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("ls -la")}}}},
		scriptStep{text: "done"})
	h.tools = []domain.Tool{&fakeTool{name: "memory_recall"}}
	ch, _ := h.run(context.Background(), "try")
	var out string
	for ev := range ch {
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil {
			out = ev.ToolCall.Output
		}
	}
	if !strings.HasPrefix(out, "["+CodeNotOffered+"]") || !strings.Contains(out, "`shell`") || strings.Contains(out, "ward_required") {
		t.Fatalf("plain command without the capability = %q", out)
	}
}

// TestKartaCallableFromScripts (20): through the real bridge — a script's
// `karta` calls go through the one dispatch path under the run's scope:
// the inner name, the hooks' block, the allowlist; the exit codes; only
// what the script prints returns.
func TestKartaCallableFromScripts(t *testing.T) {
	recall := &fakeTool{name: "memory_recall", out: `{"items":[{"record":{"content":"the auth decision: signed tokens"}}]}`}
	remember := &fakeTool{name: "memory_remember"}
	history := &fakeTool{name: "memory_history"}
	hooks := &fakeHooks{decisions: map[string]domain.HookDecision{"memory_remember": {Action: domain.HookBlock, Reason: "no writes from scripts"}}}
	sh := &scriptShell{}
	script := `
set -e
r="$(karta memory recall "auth decision")"
printf 'picked: %s\n' "$(printf '%s' "$r" | python3 -c 'import json,sys; print(json.load(sys.stdin)["items"][0]["record"]["content"][:16])')"
if karta memory remember --json '{"kind":"fact","content":"x"}' 2>/dev/null; then echo "remember ran"; else echo "remember refused ($?)"; fi
karta memory history 2>&1 | head -c 60; echo " (exit ${PIPESTATUS[0]})"
printf '%s' '{"kind":"fact","content":"from stdin"}' > payload.json
karta memory remember --json @payload.json 2>/dev/null || echo "remember via file refused ($?)"
`
	h, out := shellRun(t, sh, []domain.Tool{recall, remember}, hooks, script) // history is NOT offered
	for _, want := range []string{"picked: the auth decisio", "remember refused (3)", "[not_offered] `memory_history`", "(exit 3)", "remember via file refused (3)", "exit status 0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("script output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "signed tokens") && strings.Count(out, "signed tokens") != 0 {
		t.Fatalf("the whole recall answer leaked to the model:\n%s", out)
	}
	if got := recall.calls(); len(got) != 1 || !strings.Contains(got[0], `"query":"auth decision"`) {
		t.Fatalf("recall calls = %v", got)
	}
	if len(remember.calls()) != 0 || len(history.calls()) != 0 {
		t.Fatalf("a blocked or unoffered call ran: %v %v", remember.calls(), history.calls())
	}
	var sawRecall, sawRememberBlock bool
	for _, ev := range hooks.events() {
		if ev.ToolName == "memory_recall" {
			sawRecall = true
		}
		if ev.ToolName == "memory_remember" && ev.Event == domain.HookPreToolUse {
			sawRememberBlock = true
		}
	}
	if !sawRecall || !sawRememberBlock {
		t.Fatalf("hooks did not see the inner names: %+v", hooks.events())
	}
	// the bridge is closed with the run
	runDir := filepath.Join(filepath.Dir(h.runDir("x")), "s-"+t.Name())
	if leftovers, _ := filepath.Glob(filepath.Join(runDir, "karta-*.sock")); len(leftovers) != 0 {
		t.Fatalf("the run's socket survived the run: %v", leftovers)
	}
}

// TestScriptCallsAreRecordedNotReplayed (20): each inner call is a
// `script:` row and a frame nested under the shell step; the model's next
// request carries the script's output once and none of the inner rows.
func TestScriptCallsAreRecordedNotReplayed(t *testing.T) {
	recall := &fakeTool{name: "memory_recall", out: `{"items":[{"record":{"content":"SECRET-BODY-OF-THE-RECALL"}}]}`}
	sh := &scriptShell{}
	// a script (plain command) that calls karta and prints only five bytes
	h, _ := shellRun(t, sh, []domain.Tool{recall}, &fakeHooks{}, `r="$(karta memory recall "x")"; printf '%s' "$r" | head -c 5; echo`)
	rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
	var scriptRows int
	var stepID string
	for _, r := range rows {
		if r.Role == "tool" && r.ExecutionID != "" && strings.HasPrefix(r.ToolCallID, "script:") {
			scriptRows++
			if r.ToolName != "memory_recall" || !strings.Contains(r.Content, "SECRET-BODY") {
				t.Fatalf("script row = %+v", r)
			}
		}
	}
	if scriptRows != 1 {
		for _, r := range rows {
			t.Logf("row %+v", r)
		}
		t.Fatalf("script rows = %d, want 1", scriptRows)
	}
	var nested int
	frames := drainAll(t, h)
	for _, ev := range frames { // the shell step's frame lands after the script's calls
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && ev.ToolCall.Tool == ShellInner {
			stepID = ev.ID
		}
	}
	for _, ev := range frames {
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && ev.ToolCall.Tool != ShellInner {
			nested++
			if ev.ParentID == "" || ev.ParentID != stepID {
				t.Fatalf("inner frame not nested under the shell step: %+v (step %s)", ev, stepID)
			}
		}
	}
	if nested != 1 {
		t.Fatalf("nested frames = %d", nested)
	}
	// the model's second request: the script's output, once, and no inner row
	h.model.mu.Lock()
	last := h.model.requests[len(h.model.requests)-1]
	h.model.mu.Unlock()
	var toolMsgs int
	for _, m := range last {
		if m.Role == schema.Tool {
			toolMsgs++
			if strings.Contains(m.Content, "SECRET-BODY") {
				t.Fatalf("the inner row reached the model:\n%s", m.Content)
			}
		}
	}
	if toolMsgs != 1 {
		t.Fatalf("tool messages in the model's request = %d, want the shell step's alone", toolMsgs)
	}
	// and a later compose over the session's history skips them too
	msgs := compose("", historyMessages(rows, true), "", nil)
	for _, m := range msgs {
		if m.Role == schema.Tool && strings.Contains(m.Content, "SECRET-BODY") {
			t.Fatal("compose replayed a script row")
		}
	}
}

func drainAll(t *testing.T, h *harness) []domain.TimelineEvent {
	t.Helper()
	// the harness's run already drained the channel for shellRun; the
	// events are read back from the store instead
	evs, err := h.st.Events("s-"+t.Name(), "", 200)
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.TimelineEvent
	for _, e := range evs {
		out = append(out, domain.TimelineEvent{ID: e.ID, ParentID: e.ParentID, Kind: domain.TimelineEventKind(e.Kind),
			ToolCall: toolCallFromPayload(e.Payload)})
	}
	return out
}

func toolCallFromPayload(payload string) *domain.ToolCallPayload {
	var p struct {
		ToolCall *domain.ToolCallPayload `json:"tool_call"`
	}
	_ = json.Unmarshal([]byte(payload), &p)
	return p.ToolCall
}

// TestWardVerbs (20): the ward verbs resolve to the ward tools with the
// positional word as the argument; `ward write PATH --json {…}` merges.
func TestWardVerbs(t *testing.T) {
	// the product names its file tools read / write (agent-jk/wardtools);
	// `karta ward list` is the ward index, `karta ward ls PATH` its files
	list, use, create, read, write := &fakeTool{name: "wards"}, &fakeTool{name: "ward_use"}, &fakeTool{name: "ward_create"}, &fakeTool{name: "read"}, &fakeTool{name: "write"}
	ls := &fakeTool{name: "ward_list"}
	h := newHarness(t,
		scriptStep{calls: []schema.ToolCall{
			{ID: "w1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta ward list`)}},
			{ID: "w2", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta ward use homework`)}},
			{ID: "w3", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta ward create fresh --json {"archetype":"research"}`)}},
			{ID: "w4", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta ward ls notes`)}},
			{ID: "w6", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta ward read notes/a.md`)}},
			{ID: "w5", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta ward write notes/a.md --json '{"content":"x"}'`)}},
		}},
		scriptStep{text: "done"})
	h.tools = []domain.Tool{list, use, create, read, write, ls}
	ch, _ := h.run(context.Background(), "wards")
	var refused []string
	for ev := range ch {
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && strings.HasPrefix(ev.ToolCall.Output, "[") {
			refused = append(refused, ev.ToolCall.Output)
		}
	}
	if len(refused) != 0 {
		t.Fatalf("refusals: %v", refused)
	}
	if got := list.calls(); len(got) != 1 || strings.TrimSpace(got[0]) != "{}" {
		t.Fatalf("ward list is the index: %v", got)
	}
	for tool, want := range map[string][]string{
		list.calls()[0]: {}, use.calls()[0]: {`"name":"homework"`}, create.calls()[0]: {`"name":"fresh"`, `"archetype":"research"`},
		read.calls()[0]: {`"path":"notes/a.md"`}, write.calls()[0]: {`"path":"notes/a.md"`, `"content":"x"`}, ls.calls()[0]: {`"path":"notes"`},
	} {
		for _, w := range want {
			if !strings.Contains(tool, w) {
				t.Fatalf("args %q lack %q", tool, w)
			}
		}
	}
	// help lists them
	h2 := newHarness(t, scriptStep{calls: []schema.ToolCall{{ID: "h", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}}}}, scriptStep{text: "done"})
	h2.tools = []domain.Tool{list, use} // the index and use: listed; no files verb without ward_list
	ch2, _ := h2.run(context.Background(), "help")
	var help string
	for ev := range ch2 {
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && strings.HasPrefix(ev.ToolCall.Output, "Karta capabilities") {
			help = ev.ToolCall.Output
		}
	}
	if !strings.Contains(help, "karta ward list —") || !strings.Contains(help, "karta ward use NAME") || strings.Contains(help, "arrives in change") {
		t.Fatalf("help = %s", help)
	}
}

// TestMCPVerbs (20): `mcp call SERVER TOOL` resolves to the typed MCP tool
// when the run offers it; `mcp tools SERVER` lists them; an unoffered server
// is not_offered; the arity is enforced.
func TestMCPVerbs(t *testing.T) {
	search := &fakeTool{name: "mcp_brave-mcp_brave_web_search", out: `{"web":{"results":[]}}`}
	h := newHarness(t,
		scriptStep{calls: []schema.ToolCall{
			{ID: "m1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta mcp call brave-mcp brave_web_search --json '{"query":"ecb"}'`)}},
			{ID: "m2", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta mcp tools brave-mcp`)}},
			{ID: "m3", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta mcp call files read_file --json '{"path":"x"}'`)}},
			{ID: "m4", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta mcp call brave-mcp`)}},
		}},
		scriptStep{text: "done"})
	h.tools = []domain.Tool{search}
	ch, _ := h.run(context.Background(), "mcp")
	var outs []string
	for ev := range ch {
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil {
			outs = append(outs, ev.ToolCall.Tool+" "+ev.ToolCall.Output)
		}
	}
	if got := search.calls(); len(got) != 1 || !strings.Contains(got[0], `"query":"ecb"`) {
		t.Fatalf("mcp calls = %v", got)
	}
	if len(outs) != 4 || !strings.Contains(outs[1], "karta mcp call brave-mcp brave_web_search — fake") ||
		!strings.HasPrefix(outs[2], "bash ["+CodeNotOffered+"]") || !strings.Contains(outs[2], "mcp tools files") ||
		!strings.HasPrefix(outs[3], "bash ["+CodeInvalidInput+"]") {
		t.Fatalf("outs = %q", outs)
	}
	// help lists the server when its tools are offered
	h2 := newHarness(t, scriptStep{calls: []schema.ToolCall{{ID: "h", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs("karta help")}}}}, scriptStep{text: "done"})
	h2.tools = []domain.Tool{search}
	ch2, _ := h2.run(context.Background(), "help")
	for ev := range ch2 {
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil && strings.HasPrefix(ev.ToolCall.Output, "Karta capabilities") && !strings.Contains(ev.ToolCall.Output, "karta mcp call brave-mcp TOOL") {
			t.Fatalf("help lacks the mcp verbs:\n%s", ev.ToolCall.Output)
		}
	}
}

// TestRefusalsNameThePresent (20): a verb this build does not offer says so
// and points at help — no change number reaches the model.
func TestRefusalsNameThePresent(t *testing.T) {
	h := newHarness(t,
		scriptStep{calls: []schema.ToolCall{
			{ID: "r1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta delegate scout -- x`)}},
			{ID: "r2", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta skill show x`)}},
			{ID: "r3", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta nosuch`)}},
			{ID: "r4", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`karta help skill`)}},
		}},
		scriptStep{text: "done"})
	ch, _ := h.run(context.Background(), "refuse")
	var outs []string
	for ev := range ch {
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil {
			outs = append(outs, ev.ToolCall.Output)
		}
	}
	for i, want := range []string{"not a delegate verb", "not available in this build", "not a Karta command", "not available in this build"} {
		if !strings.Contains(outs[i], want) || !strings.Contains(outs[i], "karta help") || strings.Contains(outs[i], "change ") {
			t.Fatalf("refusal %d = %q, want %q + karta help, no change number", i, outs[i], want)
		}
	}
}

// TestBashDescriptionLeadsWithTheShell (20): the description is about
// running commands; discovery is a side door; no refusal is advertised.
func TestBashDescriptionLeadsWithTheShell(t *testing.T) {
	if !strings.HasPrefix(toolDescription, "Run a Bash command or multiline script") {
		t.Fatalf("description does not lead with the shell: %q", toolDescription)
	}
	for _, want := range []string{
		"Combine related operations in one call",
		"Use a separate call when you need to inspect a result",
		"Keep routine output compact",
		"\"karta skill load NAME\" to read one in full",
		"invoke karta inside the script",
		"karta help",
		"karta help VERB",
		"--help",
		"karta ward use NAME",
	} {
		if !strings.Contains(toolDescription, want) {
			t.Fatalf("description lacks %q:\n%s", want, toolDescription)
		}
	}
	for _, no := range []string{"ward_required", "is refused", "arrives in change", "never a whole file"} {
		if strings.Contains(toolDescription, no) {
			t.Fatalf("description advertises a refusal: %q", no)
		}
	}
}

// TestHelpReachesTheWardAndMCPVerbs (20, review P1): help knows the verbs
// this build offers — `karta help ward use`, `karta ward list --help`,
// `karta help mcp call` — and a family without a verb asks for one.
func TestHelpReachesTheWardAndMCPVerbs(t *testing.T) {
	inv := inventory([]domain.Tool{&fakeTool{name: "wards"}, &fakeTool{name: "ward_list"}, &fakeTool{name: "ward_use"}, &fakeTool{name: "shell"},
		&fakeTool{name: "mcp_brave-mcp_brave_web_search"}}, nil, false)
	cases := map[string]func(res toolResult) bool{
		"karta help ward use": func(r toolResult) bool {
			return r.code == "" && strings.Contains(r.output, "karta ward use NAME") && strings.Contains(r.output, "fake ward_use")
		},
		"karta ward list --help": func(r toolResult) bool { return r.code == "" && strings.Contains(r.output, "karta ward list") },
		"karta help mcp call": func(r toolResult) bool {
			return r.code == "" && strings.Contains(r.output, "mcp call") && strings.Contains(r.output, "brave_web_search")
		},
		"karta help ward": func(r toolResult) bool {
			return r.code == "" && strings.Contains(r.output, "karta ward commands this run may use")
		},
		"karta ward": func(r toolResult) bool {
			return r.code == CodeNotAvailable && strings.Contains(r.output, "needs a verb")
		},
		"karta ward nosuch": func(r toolResult) bool {
			return r.code == CodeNotAvailable && strings.Contains(r.output, "not a Karta command")
		},
		"karta help skill": func(r toolResult) bool {
			return r.code == CodeNotAvailable && strings.Contains(r.output, "not available in this build")
		},
		"karta mcp": func(r toolResult) bool {
			return r.code == CodeNotAvailable && strings.Contains(r.output, "needs a verb")
		},
		"karta help mcp tools": func(r toolResult) bool {
			return r.code == "" && strings.Contains(r.output, "karta mcp tools SERVER") && strings.Contains(r.output, "brave-mcp")
		},
		"karta help plan": func(r toolResult) bool {
			return r.code == CodeNotAvailable && strings.Contains(r.output, "not available in this build")
		},
		"karta help goal": func(r toolResult) bool {
			return r.code == CodeNotAvailable && strings.Contains(r.output, "not available in this build")
		},
	}
	for cmd, ok := range cases {
		if res := run(t, inv, cmd); !ok(res) {
			t.Fatalf("%s = %+v", cmd, res)
		}
	}
}

// TestParallelScriptCallsGetDistinctIds (20, review P1): a script that fans
// `karta` calls out gets distinct `script:<n>` ids — no race, no duplicate.
func TestParallelScriptCallsGetDistinctIds(t *testing.T) {
	recall := &fakeTool{name: "memory_recall", out: `{"items":[]}`}
	sh := &scriptShell{}
	script := `for i in 1 2 3 4 5 6; do karta memory recall "q$i" > /dev/null & done; wait; echo fan-out-done`
	h, out := shellRun(t, sh, []domain.Tool{recall}, &fakeHooks{}, script)
	if !strings.Contains(out, "fan-out-done") || strings.Contains(out, "exit status 1") {
		t.Fatalf("script output:\n%s", out)
	}
	rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
	ids := map[string]int{}
	for _, r := range rows {
		if strings.HasPrefix(r.ToolCallID, "script:") {
			ids[r.ToolCallID]++
		}
	}
	if len(ids) != 6 {
		t.Fatalf("script ids = %v, want six distinct", ids)
	}
	for id, n := range ids {
		if n != 1 {
			t.Fatalf("id %s used %d times", id, n)
		}
	}
}

// TestNoBridgeForAPlane (20, review P1): a plane's call (Quick Chat's
// command tool: no run, `events == nil`) never opens a bridge — the shell
// runs without a shim, no socket, no `script:` row.
func TestNoBridgeForAPlane(t *testing.T) {
	sh := &scriptShell{}
	dir := t.TempDir()
	tool := NewCommandTool(CommandToolOptions{Tools: fakeProvider{tools: []domain.Tool{sh}}, SessionID: "default", RunDir: func(string) string { return dir }})
	res := tool.Exec(context.Background(), toolArgs("echo plain-in-chat"))
	if res.Err != nil || !strings.Contains(res.Output, "plain-in-chat") {
		t.Fatalf("chat shell = %+v", res)
	}
	// no bridge anywhere: not in the plane's run directory, not in the
	// stand-in's; the engine's map is empty too
	if _, err := os.Stat(filepath.Join(dir, "karta.sock")); !os.IsNotExist(err) {
		t.Fatalf("a bridge was opened for a plane: %v", err)
	}
	planeDir := filepath.Join(os.TempDir(), "karta-plane-default")
	t.Cleanup(func() { _ = os.RemoveAll(planeDir) })
	if _, err := os.Stat(filepath.Join(planeDir, "bin")); !os.IsNotExist(err) {
		t.Fatalf("a shim was written for a plane: %v", err)
	}
	tool.(*commandTool).e.mu.Lock()
	n := len(tool.(*commandTool).e.bridges)
	tool.(*commandTool).e.mu.Unlock()
	if n != 0 {
		t.Fatalf("the engine holds %d bridge(s) after a plane's call", n)
	}
}

// slowTool is a capability that takes a while — a `karta` call on it is
// still in flight when the run ends.
type slowTool struct {
	fakeTool
	delay time.Duration
}

func (t *slowTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	t.mu.Lock()
	t.args = append(t.args, argsJSON) // recorded at entry: the tool started
	t.mu.Unlock()
	select {
	case <-time.After(t.delay):
		return domain.Result{Output: "ok:" + t.name}
	case <-ctx.Done():
		return domain.Result{Err: ctx.Err()}
	}
}

// TestInFlightKartaCallWhenTheRunEnds (20, review P1): a `karta` call still
// running when the run ends must not panic the daemon (no send on the
// closed run channel), must stop, and must leave no row after the
// terminal frame.
func TestInFlightKartaCallWhenTheRunEnds(t *testing.T) {
	slow := &slowTool{fakeTool: fakeTool{name: "memory_recall"}, delay: 1500 * time.Millisecond}
	sh := &scriptShell{}
	h := newHarness(t,
		// a script (not a mediated first token); the backgrounded call's stdio
		// is redirected so the step does not wait for it — the run ends while
		// the call is still in flight
		scriptStep{calls: []schema.ToolCall{{ID: "sh1", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(`true; karta memory recall "slow" >/dev/null 2>&1 & sleep 0.2; echo started`)}}}},
		scriptStep{text: "done"})
	h.tools = []domain.Tool{sh, slow}
	base, err := os.MkdirTemp("", "kd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	h.runDir = func(sessionID string) string { return filepath.Join(base, "runs", sessionID) }
	ch, err := h.run(context.Background(), "do it")
	if err != nil {
		t.Fatal(err)
	}
	var terminal bool
	for ev := range ch {
		if ev.Kind == domain.EventSession && ev.Text == "run completed" {
			terminal = true
		}
	}
	if !terminal {
		t.Fatal("the run did not complete")
	}
	// the bridge is gone and its context cancelled: the slow call ends soon
	time.Sleep(300 * time.Millisecond)
	rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
	var afterTerminal int
	for _, r := range rows {
		if r.Role == "tool" && strings.HasPrefix(r.ToolCallID, "script:") {
			afterTerminal++
		}
	}
	if afterTerminal != 0 {
		t.Fatalf("%d script row(s) landed after the run ended", afterTerminal)
	}
	// the call may have started while the run was live (it did: the script
	// backgrounded it); what must hold is that nothing of it lands after the
	// run — not its row, not its frame. A call arriving after the cancel
	// never starts its tool (execInner's early return): a window no test
	// can hit deterministically; the post-hook skip is recorded as defence.
	_ = slow
}

// TestKartaWithNoWordsIsRefused (20, review P2): `karta` alone is a typed
// refusal, never a silent success.
func TestKartaWithNoWordsIsRefused(t *testing.T) {
	recall := &fakeTool{name: "memory_recall"}
	sh := &scriptShell{}
	// a script (not a mediated first token) that calls a bare karta
	_, out := shellRun(t, sh, []domain.Tool{recall}, &fakeHooks{}, `true; (karta) 2>/dev/null || echo "bare karta refused ($?)"`)
	if !strings.Contains(out, "bare karta refused (3)") {
		t.Fatalf("script output:\n%s", out)
	}
}

// policyHost answers the local-only policy for a fake ward host: every
// ward and template is local-only unless said otherwise; the rest of the
// host is never asked by the guard.
type policyHost struct {
	domain.WardHost
	local bool
}

func (h policyHost) LocalOnlyWard(string) (bool, error)     { return h.local, nil }
func (h policyHost) LocalOnlyTemplate(string) (bool, error) { return h.local, nil }

// TestWardEnterGuardedByLocalOnlyPolicy (20, review round 2 P1): a run
// that did not start local-only may not enter a local-only ward or create
// one from a local-only archetype — the first engine's and the chat
// plane's rule, applied inside the hooks around ward_use / ward_create. A
// local-only run enters.
func TestWardEnterGuardedByLocalOnlyPolicy(t *testing.T) {
	use, create := &fakeTool{name: "ward_use"}, &fakeTool{name: "ward_create"}
	run := func(localOnly bool, commands ...string) []string {
		t.Helper()
		steps := []scriptStep{}
		var calls []schema.ToolCall
		for i, c := range commands {
			calls = append(calls, schema.ToolCall{ID: fmt.Sprintf("g%d", i+1), Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(c)}})
		}
		steps = append(steps, scriptStep{calls: calls}, scriptStep{text: "done"})
		h := newHarness(t, steps...)
		h.tools = []domain.Tool{use, create}
		_ = h.start()
		h.engine.deps.WardHost = func(string) domain.WardHost { return policyHost{local: true} }
		ch, err := h.engine.RunGoal(context.Background(), domain.GoalRequest{SessionID: "s-" + t.Name(), Goal: "enter", Model: "fake/m", LocalOnly: localOnly})
		if err != nil {
			t.Fatal(err)
		}
		var outs []string
		for ev := range ch {
			if ev.Kind == domain.EventToolCall && ev.ToolCall != nil {
				outs = append(outs, ev.ToolCall.Output)
			}
		}
		return outs
	}
	outs := run(false, `karta ward use vault`, `karta ward create fresh --json {"archetype":"research"}`)
	if len(outs) != 2 {
		t.Fatalf("frames = %d, want the two calls' (the run must record both refusals)", len(outs))
	}
	for i, o := range outs {
		if !strings.HasPrefix(o, "[tool_failed] local-only ward") {
			t.Fatalf("call %d on a non-local run = %q", i+1, o)
		}
	}
	if len(use.calls()) != 0 || len(create.calls()) != 0 {
		t.Fatalf("a guarded enter ran: %v %v", use.calls(), create.calls())
	}
	outs = run(true, `karta ward use vault`, `karta ward create fresh --json {"archetype":"research"}`)
	for i, o := range outs {
		if strings.HasPrefix(o, "[") {
			t.Fatalf("call %d on a local-only run = %q", i+1, o)
		}
	}
	if len(use.calls()) != 1 || len(create.calls()) != 1 {
		t.Fatalf("a local-only run's enters did not run: %v %v", use.calls(), create.calls())
	}
}

// TestScriptBound (28): a plain command is a script — 64 KiB runs as one
// step; a mediated `karta …` line keeps the parser's 16 KiB bound.
func TestScriptBound(t *testing.T) {
	sh := &scriptShell{}
	// a 40 KiB script: two thousand lines that each write a line of a file
	script := "true\n" + strings.Repeat("echo line >> big.txt\n", 2000) // 42 KiB
	if len(script) < 40<<10 || len(script) > 64<<10 {
		t.Fatalf("script size %d", len(script))
	}
	h, out := shellRun(t, sh, nil, &fakeHooks{}, script+"wc -l < big.txt")
	if !strings.Contains(out, "2000") || strings.Contains(out, "too long") {
		t.Fatalf("the 40 KiB script did not run as one step:\n%s", out)
	}
	rows, _ := h.st.Replay("s-"+t.Name(), 0, 50)
	var steps int
	for _, r := range rows {
		if r.Role == "tool" {
			steps++
		}
	}
	if steps != 1 {
		t.Fatalf("the script took %d tool steps, want 1", steps)
	}
	// a mediated command keeps the tighter bound
	med := "karta memory recall \"" + strings.Repeat("x", 20<<10) + "\""
	h2 := newHarness(t,
		scriptStep{calls: []schema.ToolCall{{ID: "m", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(med)}}}},
		scriptStep{text: "done"})
	h2.tools = []domain.Tool{&fakeTool{name: "memory_recall"}}
	ch, _ := h2.run(context.Background(), "too long")
	var refused string
	for ev := range ch {
		if ev.Kind == domain.EventToolCall && ev.ToolCall != nil {
			refused = ev.ToolCall.Output
		}
	}
	if !strings.HasPrefix(refused, "["+CodeInvalidInput+"]") || !strings.Contains(refused, "too long") {
		t.Fatalf("a 20 KiB mediated command = %q", refused)
	}
}
