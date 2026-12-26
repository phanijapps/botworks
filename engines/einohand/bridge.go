package einohand

// The run bridge (20): `karta` callable from inside a script. On the first
// `shell` call of a run the engine opens a Unix socket under the run's
// directory and puts it on the call's context; the product's shell tool
// puts a `karta` shim first on the script's PATH (it dials the socket in the
// product binary's hidden `__karta` mode). Every call arrives here as argv,
// goes through the ONE dispatch path under the run's scope — hooks under the
// inner name, the allowlist, the local-only rule — is recorded as a
// `script:` row and a frame nested under the shell step, and answers the
// script with stdout/stderr and an exit code. No capability is ever a CLI
// process.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"zbot/zh/domain"
)

// The script's contract (design D3): exit codes the shell reads.
const (
	bridgeExitOK      = 0
	bridgeExitFailed  = 1 // the capability failed
	bridgeExitRefused = 3 // a typed refusal: `[code] text` on stderr
	bridgeExitEnded   = 4 // the run ended; the socket is gone
)

// bridgeCall is what the shim sends: the words after `karta`, and the
// script's working directory (for the record).
type bridgeCall struct {
	Argv   []string `json:"argv"`
	Cwd    string   `json:"cwd"`
	StepID string   `json:"step_id,omitempty"`
}

// bridgeReply is what the engine answers.
type bridgeReply struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Code   int    `json:"code"`
	Inner  string `json:"inner"`
}

// bridge is one run's listener: the socket, the shell step the current
// script belongs to (its frames' parent), and a counter for `script:` ids.
type bridge struct {
	sock      string
	shortDir  string // when the socket could not live in the run directory
	ln        net.Listener
	ctx       context.Context // the run's, uncancelled by any one step: inner calls end when the bridge closes
	cancel    context.CancelFunc
	mu        sync.Mutex
	stepID    string
	stepScope *domain.TurnScope
	calls     int
	closed    bool

	// Script publication is serialized and scoped to the active shell step.
	publicationMu     sync.Mutex
	publicationCtx    context.Context
	publicationStep   string
	publicationResult string
	publicationCommit func() (string, error)
	engine            *Engine
	rc                runScope
	inv               []domain.Tool
	hooks             domain.HookRunner
}

// bridgeFor returns the run's bridge, opening it on first use. The caller's
// context bounds nothing here: the bridge lives as long as the run.
func (e *Engine) bridgeFor(ctx context.Context, rc runScope, inv []domain.Tool, hooks domain.HookRunner) (*bridge, error) {
	if rc.events == nil {
		return nil, errNoBridge // a plane's call (Quick Chat): no run, no bridge, no shim
	}
	// the map is touched under the lock; the filesystem work is not (a slow
	// disk must not stall Cancel/IsLive/Steer)
	e.mu.Lock()
	b, ok := e.bridges[rc.execID]
	e.mu.Unlock()
	if ok {
		return b, nil
	}
	dir := rc.rundir
	if dir == "" {
		return nil, fmt.Errorf("einohand: run %s has no run directory for its karta bridge", rc.execID)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// the socket's name is this bridge's own: two calls racing to open a
	// run's bridge never unlink each other's (the loser closes its own)
	sock := filepath.Join(dir, fmt.Sprintf("karta-%d.sock", time.Now().UnixNano()))
	shortDir := ""
	if len(sock) > maxSocketPath { // a Unix socket path is bounded (104 on Linux): a long session id gets a short home
		var err error
		if shortDir, err = os.MkdirTemp("", "karta-"); err != nil {
			return nil, err
		}
		sock = filepath.Join(shortDir, "karta.sock")
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		_ = os.Remove(shortDir)
		return nil, err
	}
	if err := os.Chmod(sock, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(sock)
		_ = os.Remove(shortDir)
		return nil, err
	}
	// the caller's context carries the run; no single step may cancel it —
	// only closeBridge does
	bctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	// Direct jobs must not inherit a script's outer invocation ID or event channel.
	var bridgeTools []domain.Tool
	for _, tool := range inv {
		if tool.Def().Name != managedJobName {
			bridgeTools = append(bridgeTools, tool)
		}
	}
	b = &bridge{sock: sock, ln: ln, ctx: bctx, cancel: cancel, shortDir: shortDir, engine: e, rc: rc, inv: bridgeTools, hooks: hooks}
	e.mu.Lock()
	if e.bridges == nil {
		e.bridges = map[string]*bridge{}
	}
	if other, ok := e.bridges[rc.execID]; ok { // two shell calls raced to open it: keep the first
		e.mu.Unlock()
		cancel()
		_ = ln.Close()
		if other.sock != sock {
			_ = os.Remove(sock)
		}
		_ = os.Remove(shortDir)
		return other, nil
	}
	e.bridges[rc.execID] = b
	e.mu.Unlock()
	go b.serve()
	return b, nil
}

// errNoBridge: the caller is a plane, not a run — no bridge is opened.
var errNoBridge = errors.New("einohand: no run, no bridge")

// closeBridge ends the run's bridge: the listener closes (a script blocked
// in a `karta` call gets exit 4), the socket file goes, the step is forgotten.
func (e *Engine) closeBridge(execID string) {
	e.mu.Lock()
	b := e.bridges[execID]
	delete(e.bridges, execID)
	e.mu.Unlock()
	if b == nil {
		return
	}
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	if b.cancel != nil {
		b.cancel() // an in-flight call stops here
	}
	_ = b.ln.Close()
	_ = os.Remove(b.sock)
	if b.shortDir != "" {
		_ = os.Remove(b.shortDir)
	}
}

// setStep records the shell step the next inner calls belong to.
func (b *bridge) setStep(id string, publicationCtx context.Context, stepScope *domain.TurnScope) {
	b.publicationMu.Lock()
	defer b.publicationMu.Unlock()
	b.mu.Lock()
	b.stepID = id
	b.stepScope = stepScope
	b.mu.Unlock()
	b.publicationCtx, b.publicationStep = publicationCtx, id
	b.publicationResult, b.publicationCommit = "", nil
}

// finishStep waits for any admitted publication and closes the step's authority.
func (b *bridge) finishStep(ctx context.Context, approved bool) string {
	b.publicationMu.Lock()
	defer b.publicationMu.Unlock()
	b.mu.Lock()
	b.stepID = ""
	b.stepScope = nil
	b.mu.Unlock()
	result := b.publicationResult
	if b.publicationCommit != nil {
		if approved && ctx.Err() == nil {
			var err error
			result, err = b.publicationCommit()
			if err != nil {
				result = "Could not stage the result card. Try again."
			}
		} else {
			result = "Result card was not staged because the shell step was not approved."
		}
	}
	b.publicationCtx, b.publicationStep = nil, ""
	b.publicationResult, b.publicationCommit = "", nil
	return result
}

func (b *bridge) serve() {
	for {
		c, err := b.ln.Accept()
		if err != nil {
			return
		}
		go b.answer(c)
	}
}

// answer handles one shim call: argv → one command → the one dispatch path
// → the record → the reply.
func (b *bridge) answer(c net.Conn) {
	defer c.Close()
	var call bridgeCall
	if err := json.NewDecoder(c).Decode(&call); err != nil || len(call.Argv) == 0 {
		_ = json.NewEncoder(c).Encode(bridgeReply{Stderr: "[invalid_input] karta takes a verb", Code: bridgeExitRefused})
		return
	}
	b.mu.Lock()
	closed, step, n, scope := b.closed, b.stepID, b.calls+1, b.stepScope
	b.calls = n
	b.mu.Unlock()
	if closed {
		_ = json.NewEncoder(c).Encode(bridgeReply{Stderr: "[run_ended] the run has ended", Code: bridgeExitEnded})
		return
	}
	// the shell already tokenised: re-quote each word so the one parser
	// sees them as the literals they are (a JSON object stays one token)
	words := make([]string, 0, len(call.Argv)+1)
	words = append(words, mediatedWord)
	for _, a := range call.Argv {
		words = append(words, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
	}
	ctx, cancel := context.WithTimeout(scope.Attach(b.ctx), bridgeCallTimeout)
	ctx = domain.NextTool(ctx)
	tool := domain.StartPhase(ctx, domain.ToolCall)
	defer cancel()
	rc := b.rc
	rc.actionInvocation = newEventID()
	inventory := b.inv
	rc.events = nil        // persisted + published only: a closed run channel must never be sent to
	rc.losses = &lossLog{} // a lost write here is logged, never fails the run
	var res toolResult
	publicationLocked := false
	cmd, err := Parse(strings.Join(words, " "))
	if err != nil {
		res = refusalResult(ToolName, CodeInvalidInput, err.Error())
	} else if cmd.Verb == "job run" && !cmd.Help {
		res = refusalResult(managedJobName, CodeNotOffered, "Managed jobs require a direct root tool call.")
	} else if cmd.Verb == "artifact publish" && !cmd.Help {
		res = refusalResult(artifactToolName, CodeNotOffered, "publish using a separate direct karta artifact publish command after the file is written")
	} else if cmd.Verb == "ui publish" && !cmd.Help {
		b.publicationMu.Lock()
		publicationLocked = true
		if b.publicationCtx == nil || b.publicationStep != step || call.StepID != step || b.publicationCtx.Err() != nil {
			res = refusalResult(surfaceToolName, CodeNotOffered, "include a literal `karta ui publish` invocation in the active Bash command, or publish directly")
		} else if b.publicationCommit != nil {
			res = refusalResult(surfaceToolName, CodeNotOffered, "a result card is already prepared for this shell step")
		} else {
			// Defer the approved inner candidate until the outer shell hook
			// also approves the step. No background call can commit it late.
			pubCtx, cancelPublication := context.WithTimeout(b.publicationCtx, bridgeCallTimeout)
			defer cancelPublication()
			pubCtx = context.WithValue(pubCtx, scriptSurfaceApprovalKey{}, func(commit func() (string, error)) { b.publicationCommit = commit })
			rc.losses = b.rc.losses
			res = b.engine.dispatch(pubCtx, rc, inventory, b.hooks, cmd, time.Now())
			b.publicationResult = res.output
		}
	} else {
		res = b.engine.dispatch(ctx, rc, inventory, b.hooks, cmd, time.Now())
	}
	tool.EndTool(ctx, res.err != "", len(res.output))
	// the record: one row and one frame per inner call, nested under the
	// shell step; the model never replays these rows (they are the person's).
	// The re-check and the writes sit under the bridge's lock: closeBridge
	// takes it too, so nothing lands after the run's bridge closed — the
	// script reads exit 4 and the call is not recorded.
	res.eventID = rc.actionInvocation
	record := res
	if res.inner == connectorActionTool && res.err == "" {
		record.output = "Connector action result returned to the calling execution."
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		if publicationLocked {
			b.publicationMu.Unlock()
		}
		_ = json.NewEncoder(c).Encode(bridgeReply{Stderr: "[run_ended] the run has ended", Code: bridgeExitEnded})
		return
	}
	if b.engine.deps.Store != nil {
		if _, err := b.engine.appendToolRow(rc, fmt.Sprintf("script:%d", n), record.inner, record.output); err != nil {
			rc.losses.add("script row", err)
		}
	}
	b.engine.emitScriptCall(ctx, rc, record, step, call.Cwd)
	b.mu.Unlock() // the reply goes to the script outside the lock: a stalled reader never holds the run's exit
	if publicationLocked {
		b.publicationMu.Unlock()
	}
	if n := rc.losses.count(); n > 0 {
		log.Printf("einohand: bridge: %d durable write(s) failed; first: %s", n, rc.losses.first())
	}
	reply := bridgeReply{Inner: res.inner, Code: bridgeExitOK, Stdout: res.output}
	switch {
	case res.code != "":
		reply = bridgeReply{Inner: res.inner, Code: bridgeExitRefused, Stderr: res.output}
	case res.err != "":
		reply = bridgeReply{Inner: res.inner, Code: bridgeExitFailed, Stderr: res.output}
	}
	_ = json.NewEncoder(c).Encode(reply)
}

// bridgeCallTimeout bounds one inner call (a script's own timeout bounds
// the whole script).
const bridgeCallTimeout = 5 * time.Minute

// maxSocketPath keeps the socket path under the kernel's limit for Unix
// sockets (104 bytes on Linux, 104 on macOS).
const maxSocketPath = 96
