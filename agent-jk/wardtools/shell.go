package wardtools

// shell: bounded bash execution pinned to the ACTIVE ward
// (ward-v2's execution plane — agentzero's proven shape). The command
// runs with the ward root as its working directory for the whole
// invocation; env is scrubbed to a safe allowlist plus ward vars; the
// combined output is capped. A non-zero exit is a RESULT (the model
// reacts to it), not a tool error — only refusals and setup failures
// error.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Shell execution bounds (recorded trust decision: unsandboxed,
// cwd-pinned — the operator's agentzero parity).
const (
	shellDefaultTimeout = 120 * time.Second
	shellMaxTimeout     = 300 * time.Second
	// shellCaptureCap bounds what the process may write into memory
	// before the tool stops buffering (a runaway cannot exhaust RAM).
	shellCaptureCap = 8 << 20 // 8MB combined stdout+stderr
	// Presentation limits for what the MODEL sees (Pi's two limits plus
	// Hermes's per-line cap; whichever is hit first wins). The full text
	// is persisted to the ward when any of them truncates.
	shellShowBytes = 50 << 10 // 50KB
	shellShowLines = 2000
	shellShowLine  = 2000 // one very long line (minified JSON, PDF text) is cut, not just the total
	shellHeadShare = 0.4  // of the shown budget: head (context) + tail (result, errors)
	// shellLogDir is where truncated output lands, inside the ward.
	shellLogDir = "data/shell"
)

// shellEnvAllow is the environment a ward command sees (everything
// else is scrubbed — no credentials leak into ward processes).
var shellEnvAllow = []string{"PATH", "HOME", "LANG", "LC_ALL", "TERM", "TMPDIR"}

// ShellTool is shell(command, timeout_seconds?) — offered to
// hosted runs (root AND children: children execute inside the ward).
type ShellTool struct{ Host *Host }

// Name implements Tool.
func (t ShellTool) Name() string { return "shell" }

// Def implements Tool.
func (t ShellTool) Def() Def {
	return Def{
		Name: "shell",
		Description: "Run a bash command INSIDE the active ward (its directory is the working directory for the whole command). " +
			"Use it to execute the ward's apps/ scripts, install deps, transform data, and generate reports/. " +
			"Output is summarized for you (50KB / 2000 lines / 2000 chars per line; head and tail kept) and the FULL output is saved to data/shell/ when cut — read that file by range if you need more. " +
			"Never pipe through head/tail just to shorten output; the tool already does that and keeps the whole text. " +
			"Env is scrubbed; default timeout 120s (max 300). " +
			"Requires an active ward — enter one with ward_use first.",
		ParamsJSON: `{"type":"object","properties":{
			"command":{"type":"string","description":"the bash command (runs with the ward root as cwd; prefer relative paths)"},
			"timeout_seconds":{"type":"integer","description":"optional timeout (default 120, max 300)"}
		},"required":["command"]}`,
	}
}

// limitWriter caps accumulated output and records truncation.
type limitWriter struct {
	buf       strings.Builder
	remaining int
	truncated bool
}

func (lw *limitWriter) Write(p []byte) (int, error) {
	n := len(p)
	if lw.remaining <= 0 {
		lw.truncated = true
		return n, nil // swallow but report success (bounded capture)
	}
	if len(p) > lw.remaining {
		p = p[:lw.remaining]
		lw.truncated = true
	}
	lw.buf.Write(p)
	lw.remaining -= len(p)
	return n, nil
}

// Exec runs the command in the ward.
func (t ShellTool) Exec(ctx context.Context, args string) Result {
	var parsed struct {
		Command        string `json:"command"`
		TimeoutSeconds *int   `json:"timeout_seconds"`
	}
	if err := decodeArgs(args, &parsed); err != nil {
		return Result{Err: fmt.Errorf("shell: %w", err)}
	}
	command := strings.TrimSpace(parsed.Command)
	if command == "" {
		return Result{Err: fmt.Errorf("shell: command must not be empty")}
	}
	view := t.Host.state()
	if view == nil {
		return Result{Err: fmt.Errorf("shell: no active ward — call ward_use(name=...) first")}
	}
	timeout := shellDefaultTimeout
	if parsed.TimeoutSeconds != nil {
		timeout = time.Duration(*parsed.TimeoutSeconds) * time.Second
		if timeout > shellMaxTimeout {
			timeout = shellMaxTimeout
		}
		if timeout <= 0 {
			timeout = shellDefaultTimeout
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "bash", "-lc", command)
	cmd.Dir = view.Dir
	env := []string{
		"WARD_DIR=" + view.Dir,
		"WARD_NAME=" + view.Name,
	}
	for _, k := range shellEnvAllow {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	cmd.Env = env
	// Process-group discipline (platform split): the command runs as
	// its own group leader; on timeout/cancel the WHOLE group is
	// signaled — a background descendant cannot outlive the bound.
	setupGroupKill(cmd)
	cmd.WaitDelay = 2 * time.Second

	lw := &limitWriter{remaining: shellCaptureCap}
	cmd.Stdout, cmd.Stderr = lw, lw
	start := time.Now()
	err := cmd.Run()
	full := lw.buf.String()
	if lw.truncated {
		full += "\n[capture stopped at 8MB; the process output beyond this was not buffered]"
	}
	shown, summary := summarizeShellOutput(full)
	var b strings.Builder
	fmt.Fprintf(&b, "$ %s\n", command)
	b.WriteString(shown)
	if summary != "" {
		// Something was omitted: persist the whole text in the ward so the
		// model can read it back by range (and so nothing it ran is lost).
		if path, perr := persistShellOutput(view.Dir, full); perr != nil {
			fmt.Fprintf(&b, "\n[%s; full output could not be saved: %v]", summary, perr)
		} else {
			fmt.Fprintf(&b, "\n[%s; full output saved to %s]", summary, path)
		}
	}
	if runCtx.Err() == context.DeadlineExceeded {
		fmt.Fprintf(&b, "\n[timeout after %s]", timeout)
	} else if err != nil {
		fmt.Fprintf(&b, "\n[exit: %s]", err)
	}
	fmt.Fprintf(&b, "\n[%s in %s]", time.Since(start).Round(time.Millisecond), view.Name)
	return Result{Output: b.String(), Failed: err != nil || runCtx.Err() != nil}
}
