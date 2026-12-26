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
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/shellroute"
	"zbot/zh/domain"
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

var windowsShellEnvAllow = []string{"SystemRoot", "WINDIR", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "COMSPEC", "PATHEXT", "HOMEDRIVE", "HOMEPATH", "ProgramFiles", "ProgramFiles(x86)"}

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
			"Without a ward the command runs in the run's directory; `karta ward use NAME` enters one.",
		ParamsJSON: `{"type":"object","properties":{
			"command":{"type":"string","description":"the bash command (runs with the ward root as cwd; prefer relative paths)"},
			"timeout_seconds":{"type":"integer","description":"optional timeout (default 120, max 300)"}
		},"required":["command"]}`,
	}
}

// writeKartaShim publishes the run's `karta` shim under <dir>/.karta/bin
// (create-if-absent) and the shell function a login shell sources
// (<dir>/.karta/karta.env, named by BASH_ENV — a profile that resets PATH
// cannot hide it). It returns the PATH entry and the function file.
func writeKartaShim(dir, mode string) (string, string, error) {
	root := filepath.Join(dir, ".karta")
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return "", "", err
	}
	call := strings.TrimSpace("\"$KARTA_BIN\" " + mode + " \"$@\"")
	if runtime.GOOS == "windows" {
		call = "env MSYS2_ARG_CONV_EXCL='*' MSYS2_ENV_CONV_EXCL='KARTA_SOCKET;KARTA_STEP;KARTA_BIN' " + call
	}
	fn := filepath.Join(root, "karta.env")
	// rewritten every call: daemon-owned, disposable, and the client mode
	// may change when the `karta-bridge` binary appears beside the product
	if err := os.WriteFile(filepath.Join(bin, "karta"), []byte("#!/bin/sh\nexec "+call+"\n"), 0o755); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(root, "karta.env"), []byte("# karta (20): the run bridge's client, as a shell function\nkarta() { "+call+"; }\n"), 0o644); err != nil {
		return "", "", err
	}
	return bin, fn, nil
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// limitWriter caps accumulated output and records truncation.
type limitWriter struct {
	buf       strings.Builder
	remaining int
	truncated bool
	job       domain.ManagedProcess
	observed  int64
}

func (lw *limitWriter) Write(p []byte) (int, error) {
	n := len(p)
	if lw.job != nil {
		lw.observed += int64(n)
		lw.job.Progress(lw.observed)
	}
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

// One notice per long command. Join a racing callback before the result
// is returned, so progress cannot outlive the tool or execution.
func shellWaitNotice(ctx context.Context) func() {
	notify := domain.ShellProgressFrom(ctx)
	if notify == nil {
		return func() {}
	}
	start := time.Now()
	done := make(chan struct{})
	waitCtx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(10*time.Second, func() {
		defer close(done)
		if waitCtx.Err() == nil {
			notify(waitCtx, time.Since(start))
		}
	})
	return func() {
		cancel()
		if !timer.Stop() {
			<-done
		}
	}
}

// Exec runs the command in the ward.
func (t ShellTool) Exec(ctx context.Context, args string) (result Result) {
	setup := domain.StartPhase(ctx, domain.ToolPreparation)
	defer func() {
		if result.Err != nil {
			setup.End(result.Err)
		}
	}()
	var parsed struct {
		Command        string `json:"command"`
		TimeoutSeconds *int   `json:"timeout_seconds"`
	}
	parse := domain.StartPhase(ctx, domain.ShellArguments)
	err := decodeArgs(args, &parsed)
	parse.End(err)
	if err != nil {
		return Result{Err: fmt.Errorf("shell: %w", err)}
	}
	command := strings.TrimSpace(parsed.Command)
	if command == "" {
		return Result{Err: fmt.Errorf("shell: command must not be empty")}
	}
	// Precedence: explicit agent folder override on ctx > active ward > session run directory.
	// Note: folder containment is a Rule 1 workspace guard (validated before and
	// after MkdirAll), not an OS kernel sandbox.
	workspace := domain.StartPhase(ctx, domain.ShellWorkspace)
	var view *wardState
	logRoot := ""
	agentFolderActive := false
	if folder, ok := domain.WorkDirFrom(ctx); ok {
		homeDir := t.Host.getHomeDir()
		safeDir, verr := registry.ValidateAgentFolder(folder, homeDir)
		if verr != nil {
			return Result{Err: fmt.Errorf("shell: agent folder rejected: %w", verr)}
		}
		if err := os.MkdirAll(safeDir, 0o755); err != nil {
			return Result{Err: fmt.Errorf("shell: agent folder: %w", err)}
		}
		// Re-check after MkdirAll against symlink swaps before launching bash.
		safeDir, verr = registry.ValidateAgentFolder(safeDir, homeDir)
		if verr != nil {
			return Result{Err: fmt.Errorf("shell: agent folder rejected after mkdir: %w", verr)}
		}
		view = &wardState{Name: "agent folder", Dir: safeDir}
		agentFolderActive = true
		// Keep truncated output logs strictly out of the user's project folder.
		if scope, inRun := domain.RunScopeFrom(ctx); inRun && t.Host != nil && t.Host.runDir != nil {
			logRoot = t.Host.runDir(scope.SessionID)
		} else {
			logRoot = filepath.Join(os.TempDir(), "karta-shell-logs")
		}
	}
	if view == nil && t.Host != nil {
		view = t.Host.state()
	}
	if view == nil {
		// no ward entered: the run's own directory (20) — the shell is the
		// default path, a ward is a place; without a run (no scope on the
		// context) or a policy, the first engine's rule holds
		scope, inRun := domain.RunScopeFrom(ctx)
		if !inRun || t.Host == nil || t.Host.runDir == nil {
			return Result{Err: fmt.Errorf("shell: no active ward and no run directory — run `karta ward use NAME` first")}
		}
		dir := t.Host.runDir(scope.SessionID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return Result{Err: fmt.Errorf("shell: run directory: %w", err)}
		}
		view = &wardState{Name: "run directory", Dir: dir}
	}
	if logRoot == "" && !agentFolderActive {
		logRoot = view.Dir
	}
	workspace.End(nil)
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
	routing := domain.StartPhase(ctx, domain.ToolRouting)
	route, available := shellroute.Find(domain.ShellRuntimeFrom(ctx))
	routing.End(nil)
	if !available {
		return Result{Err: fmt.Errorf("shell: the requested interpreter is unavailable on this host")}
	}
	environment := domain.StartPhase(ctx, domain.ShellEnvironment)
	env := []string{
		"WARD_DIR=" + view.Dir,
		"WARD_NAME=" + view.Name,
	}
	allowed := shellEnvAllow
	if runtime.GOOS == "windows" {
		allowed = append(append([]string(nil), allowed...), windowsShellEnvAllow...)
	}
	for _, k := range allowed {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	// The run's `karta` bridge (20): a shim first on PATH that dials the
	// engine's socket in this binary's `__karta` mode — a script can call
	// Karta's own capabilities, and nothing is a CLI process. The shim
	// lives in the RUN directory (never in the person's ward); a login
	// shell's profile may reset PATH, so a `karta` function is sourced
	// through BASH_ENV as well.
	environment.End(nil)
	scope, _ := domain.RunScopeFrom(ctx)
	scriptDir := ""
	if t.Host != nil && t.Host.runDir != nil && scope.SessionID != "" {
		scriptDir = t.Host.runDir(scope.SessionID)
	}
	bridge, hasBridge := domain.RunBridgeFrom(ctx)
	bridged := hasBridge && bridge.Socket != ""
	if bridged {
		shim := domain.StartPhase(ctx, domain.ShellShim)
		if t.Host == nil || t.Host.runDir == nil || scope.SessionID == "" {
			return Result{Err: fmt.Errorf("shell: karta shim: no run directory for the shim (never the ward)")}
		}
		shimDir := t.Host.runDir(scope.SessionID)
		if err := os.MkdirAll(shimDir, 0o755); err != nil {
			return Result{Err: fmt.Errorf("shell: karta shim: %w", err)}
		}
		self, err := os.Executable()
		if err != nil {
			return Result{Err: fmt.Errorf("shell: karta shim: this binary: %w", err)}
		}
		// the client is the little `karta-bridge` binary beside this one when the
		// product ships it (no engine libraries: a script's output stays
		// clean); otherwise this binary in its `__karta` mode
		client, mode := self, "__karta"
		bridgeName := "karta-bridge"
		if runtime.GOOS == "windows" {
			bridgeName += ".exe"
		}
		if beside := filepath.Join(filepath.Dir(self), bridgeName); fileExists(beside) {
			client, mode = beside, ""
		}
		env = append(env, "KARTA_SOCKET="+bridge.Socket, "KARTA_STEP="+bridge.StepID, "KARTA_BIN="+client, "KARTA_MODE="+mode)
		if route.Name == shellroute.Bash && !route.WSL {
			bin, fn, err := writeKartaShim(shimDir, mode)
			if err != nil {
				return Result{Err: fmt.Errorf("shell: karta shim: %w", err)}
			}
			env = append(env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "BASH_ENV="+fn)
		}
		shim.End(nil)
	}
	if route.WSL {
		// Do not forward unrelated inherited WSLENV entries. The socket and
		// client paths stay in Windows format for the native bridge.
		env = append(env, "WSLENV=WARD_DIR/p:WARD_NAME:KARTA_SOCKET:KARTA_STEP:KARTA_BIN:KARTA_MODE")
	}
	cmd, cleanup, err := shellCommand(runCtx, route, command, scriptDir, view.Dir, bridged)
	if err != nil {
		return Result{Err: fmt.Errorf("shell: prepare %s: %w", route.Name, err)}
	}
	defer cleanup()
	cmd.Dir = view.Dir
	cmd.Env = env
	// Unix terminates the process group; Windows terminates the shell process.
	setupGroupKill(cmd)
	cmd.WaitDelay = 2 * time.Second

	job := domain.ManagedProcessFrom(ctx)
	lw := &limitWriter{remaining: shellCaptureCap, job: job}
	cmd.Stdout, cmd.Stderr = lw, lw
	setup.End(nil)
	source := domain.StartPhase(ctx, domain.ShellWorkspace)
	identity, identityErr := t.Host.SourceIdentity()
	if agentFolderActive || identity.Ward != "" && (identity.Ward != view.Name || identity.Epoch != view.epoch) || identity.Ward == "" && view.Name != "run directory" {
		identityErr = fmt.Errorf("shell: source unavailable")
	}
	source.End(identityErr)
	start := time.Now()
	launch := domain.StartPhase(ctx, domain.ProcessStart)
	if job != nil {
		err = job.Start(runCtx, cmd.Start)
	} else {
		err = cmd.Start()
	}
	launch.End(err)
	if job != nil && err != nil && cmd.Process != nil {
		// The pinned source can change during launch. Join the child even
		// when the guard rejects the post-start identity check.
		cancel()
		_ = cmd.Wait() //nolint:errcheck // return the authorization failure
		return Result{Err: err}
	}
	if err == nil {
		if job != nil {
			if err := job.Started(); err != nil {
				cancel()
				job.Waited(cmd.Wait(), runCtx.Err())
				return Result{Err: err}
			}
		}
		wait := domain.StartPhase(ctx, domain.ProcessWait)
		stopNotice := shellWaitNotice(runCtx)
		err = cmd.Wait()
		if job != nil {
			job.Waited(err, runCtx.Err())
		}
		stopNotice()
		if runCtx.Err() != nil {
			wait.End(runCtx.Err())
		} else {
			wait.End(err)
		}
	}
	output := domain.StartPhase(ctx, domain.OutputHandling)
	capture := domain.StartPhase(ctx, domain.ShellCapture)
	full := lw.buf.String()
	if lw.truncated {
		full += "\n[capture stopped at 8MB; the process output beyond this was not buffered]"
	}
	capture.End(nil)
	summarize := domain.StartPhase(ctx, domain.ShellSummary)
	shown, summary := summarizeShellOutput(full)
	summarize.End(nil)
	var b strings.Builder
	fmt.Fprintf(&b, "$ %s\n", command)
	b.WriteString(shown)
	if summary != "" {
		// Something was omitted: persist the whole text in logRoot (the ward, or the
		// session run dir when operating in a user project folder).
		save := domain.StartPhase(ctx, domain.ShellPersistence)
		path, perr := persistShellOutput(logRoot, full)
		if perr != nil {
			fmt.Fprintf(&b, "\n[%s; full output could not be saved: %v]", summary, perr)
		} else {
			reported := path
			if logRoot != view.Dir {
				reported = filepath.Join(logRoot, filepath.FromSlash(path))
			}
			fmt.Fprintf(&b, "\n[%s; full output saved to %s]", summary, reported)
			if identityErr == nil {
				result.Recovery = t.Host.shellRecovery(identity, logRoot, path, full)
			}
		}
		save.End(perr)
	}
	if runCtx.Err() == context.DeadlineExceeded {
		fmt.Fprintf(&b, "\n[timeout after %s]", timeout)
	} else if err != nil {
		fmt.Fprintf(&b, "\n[exit: %s]", err)
	}
	fmt.Fprintf(&b, "\n[%s in %s]", time.Since(start).Round(time.Millisecond), view.Name)
	output.End(nil)
	result.Output = b.String()
	result.Failed = err != nil || runCtx.Err() != nil
	result.EvidenceIncomplete = lw.truncated || summary != ""
	return result
}
