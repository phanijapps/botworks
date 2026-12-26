package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// The daemon's lifecycle (cli-lifecycle): start it as a separate process
// and check on it. The CLI executes the binary and reads none of its
// state; the one file it creates under the home is the daemon log its
// detached mode redirects to. With --home the home reaches EVERY file:
// passed as the daemon's flag (the daemon honors it itself since
// daemon-parity-2) AND as ZBOT_HOME (belt-and-braces); without --home
// nothing is set and the daemon resolves its own home.

// errDetachedUnsupported is returned where a new session cannot be made
// (Windows); --foreground works everywhere.
var errDetachedUnsupported = errors.New("detached mode is unsupported here; use --foreground")

// errAlreadyListening: something answers at the expected address.
var errAlreadyListening = errors.New("a daemon already answers there; not starting a second one (stop it, or pass --address)")

// errDetachedNeedsHome: the detached log lives under the home.
var errDetachedNeedsHome = errors.New("detached mode needs --home (the daemon log lives there); or use --foreground")

// idleHintDelay is how long a quiet stream waits before `watch` says so —
// a variable so the unit test does not pay the real 2 s (the budget gate
// counts every test).
var idleHintDelay = 2 * time.Second

const (
	buildHint    = "build it with: task build:agent-jk (the product, with its UI) or task build:daemon (headless)"
	logName      = "zbotd.log"
	stopGrace    = 15 * time.Second // then SIGKILL
	pollEvery    = 100 * time.Millisecond
	logTailLines = 20
)

type startOpts struct {
	home       string // absolute, or ""
	bin        string
	address    string // the EXPECTED address
	foreground bool
	timeout    time.Duration
}

func newDaemonCmd(api apiProvider) *cobra.Command {
	cmd := &cobra.Command{Use: "daemon", Short: "Start the daemon and check on it"}
	cmd.AddCommand(newDaemonStartCmd(api), newDaemonStatusCmd(api), newDaemonStopCmd(api), newDaemonSetupCmd())
	cmd.PersistentFlags().String("daemon", "", "the zbotd binary (default: zbotd on PATH)")
	cmd.PersistentFlags().String("home", "", "the daemon's home — passed as --home AND set as ZBOT_HOME so every file lands under it (default: the daemon resolves its own)")
	cmd.PersistentFlags().Bool("foreground", false, "run attached to this terminal (Ctrl-C is the daemon's graceful stop)")
	cmd.PersistentFlags().Duration("timeout", 15*time.Second, "how long to wait for the daemon to answer its health — or, for stop, to stop answering")
	return cmd
}

func newDaemonStartCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "Run zbotd as a separate process (detached by default) and wait until it answers its health",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			opts, err := startOptsFrom(cmd)
			if err != nil {
				return err
			}
			ctx, stop := notifyInterrupt(cmd)
			defer stop()
			return daemonStart(ctx, cmd, opts)
		},
	}
}

// startOptsFrom reads the flags: --home absolutized once (a leading ~ is a
// usage error — the shell does not expand it and the daemon would
// bootstrap <cwd>/~); the address is the EXPECTED one (the daemon's own
// config decides where it listens — the CLI never reads it).
func startOptsFrom(cmd *cobra.Command) (startOpts, error) {
	home, err := flagString(cmd, "home")
	if err != nil {
		return startOpts{}, usageError{err}
	}
	bin, err := flagString(cmd, "daemon")
	if err != nil {
		return startOpts{}, usageError{err}
	}
	fg, err := cmd.Flags().GetBool("foreground")
	if err != nil {
		return startOpts{}, usageError{err}
	}
	timeout, err := cmd.Flags().GetDuration("timeout")
	if err != nil {
		return startOpts{}, usageError{err}
	}
	home, err = normalizeHome(home)
	if err != nil {
		return startOpts{}, usageError{err}
	}
	if !fg && home == "" {
		return startOpts{}, usageError{errDetachedNeedsHome}
	}
	addrFlag, err := flagInherited(cmd, "address")
	if err != nil {
		return startOpts{}, usageError{err}
	}
	addr, err := resolveAddress(addrFlag, os.Getenv("ZBOT_ADDRESS"))
	if err != nil {
		return startOpts{}, usageError{err}
	}
	bin, err = resolveDaemonBin(bin)
	if err != nil {
		return startOpts{}, err
	}
	return startOpts{home: home, bin: bin, address: addr, foreground: fg, timeout: timeout}, nil
}

// flagString reads one of the command's own flags.
func flagString(cmd *cobra.Command, name string) (string, error) { return cmd.Flags().GetString(name) }

// flagInherited reads a flag defined on the root (the persistent --address).
func flagInherited(cmd *cobra.Command, name string) (string, error) {
	return cmd.InheritedFlags().GetString(name)
}

// normalizeHome: "" stays "", a relative path becomes absolute, "~" is refused.
func normalizeHome(home string) (string, error) {
	home = strings.TrimSpace(home)
	if home == "" {
		return "", nil
	}
	if strings.HasPrefix(home, "~") {
		return "", fmt.Errorf("--home %q starts with ~, which the shell does not expand here; pass an absolute path", home)
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return "", err
	}
	return abs, nil
}

// childSpec is what the daemon process gets: its arguments, its
// environment additions, and (detached) its log.
type childSpec struct {
	args    []string
	env     []string // appended to os.Environ()
	logPath string   // "" when attached
}

func childSpecFor(home string, foreground bool) childSpec {
	spec := childSpec{}
	if home != "" {
		spec.args = []string{"--home", home}
		// ZBOT_HOME: the historical belt-and-braces (the daemon now honors
		// --home itself). GO_TOKENIZER: the tokenizer library creates its
		// cache directory at package init from this variable — point it
		// under the home so nothing lands in ~/.cache (daemon-parity-2 D-N4).
		spec.env = []string{"ZBOT_HOME=" + home, "GO_TOKENIZER=" + filepath.Join(home, "data", "cache", "tokenizer")}
	}
	if !foreground && home != "" {
		spec.logPath = filepath.Join(home, logName)
	}
	return spec
}

func notifyInterrupt(cmd *cobra.Command) (context.Context, context.CancelFunc) {
	return signalNotify(cmd.Context(), os.Interrupt)
}

// newHealthAPI builds the client the lifecycle commands probe the daemon
// with — the daemon they START, at the expected address, not the root's
// injected provider. A seam so the refusal can be unit-tested.
var newHealthAPI = newGenAPI

// daemonStart: refuse a busy address, spawn, then wait for health while
// watching the child's exit. A timeout NEVER kills the daemon.
func daemonStart(ctx context.Context, cmd *cobra.Command, opts startOpts) error {
	out := cmd.OutOrStdout()
	health, err := newHealthAPI(opts.address)
	if err != nil {
		return err
	}
	probeCtx, cancelProbe := context.WithTimeout(ctx, opts.timeout)
	defer cancelProbe()
	if _, err := health.Health(probeCtx); err == nil {
		return fmt.Errorf("%w (at %s)", errAlreadyListening, opts.address)
	}
	if err := ctx.Err(); err != nil { // Ctrl-C during the probe: never spawn
		return err
	}
	spec := childSpecFor(opts.home, opts.foreground)
	c := exec.Command(opts.bin, spec.args...) // never CommandContext: its cancel is SIGKILL
	if err := setNewSession(c); err != nil {  // refuse BEFORE creating anything under the home
		return err
	}
	c.Env = append(os.Environ(), spec.env...)
	var log *os.File
	logOffset := int64(0)
	if spec.logPath != "" {
		if err := os.MkdirAll(opts.home, 0o755); err != nil {
			return err
		}
		log, err = os.OpenFile(spec.logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer log.Close()
		if st, err := log.Stat(); err == nil {
			logOffset = st.Size()
		}
		c.Stdout, c.Stderr = log, log // one *os.File: no pipe, no copying goroutine, nothing to SIGPIPE
		devNull, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
		if err != nil {
			return fmt.Errorf("open %s: %w", os.DevNull, err)
		}
		defer devNull.Close()
		c.Stdin = devNull
	} else {
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, cmd.OutOrStdout(), cmd.ErrOrStderr()
	}
	if err := c.Start(); err != nil {
		return fmt.Errorf("start %s: %w", opts.bin, err)
	}
	pid := c.Process.Pid
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	exited := func() (int, bool) {
		select {
		case err := <-done:
			return exitCode(err), true
		default:
			return 0, false
		}
	}

	// Attached: Ctrl-C is the daemon's graceful stop; the daemon's own exit ends us too.
	if opts.foreground {
		ready, reported := false, false
		deadline := time.Now().Add(opts.timeout)
		tick := time.NewTicker(pollEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "stopping zbotd …"); err != nil {
					return err
				}
				code := stopDaemon(c.Process, done)
				if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "zbotd stopped (status %d)\n", code); err != nil {
					return err
				}
				return errInterrupted
			case err := <-done:
				return fmt.Errorf("zbotd exited with status %d before %s", exitCode(err), verdict(ready, opts.address))
			case <-tick.C:
				if !ready {
					if _, err := health.Health(ctx); err == nil {
						ready = true
						if _, err := fmt.Fprintf(out, "zbotd %d at %s (foreground; Ctrl-C to stop)\n", pid, opts.address); err != nil {
							return err
						}
					} else if time.Now().After(deadline) && !reported {
						reported = true // stay attached; say so once (no log in the foreground)
						if _, err := fmt.Fprintln(cmd.ErrOrStderr(), timeoutMsg(pid, opts.address, opts.timeout, "")); err != nil {
							return err
						}
					}
				}
			}
		}
	}

	// Detached: wait for health, watching the exit; never kill on timeout.
	deadline := time.Now().Add(opts.timeout)
	for {
		if code, did := exited(); did {
			return errors.New(exitedMsg(code, opts.address, appendedLog(spec.logPath, logOffset)))
		}
		if _, err := health.Health(ctx); err == nil {
			_, err := fmt.Fprintf(out, "zbotd %d at %s\n", pid, opts.address)
			return err
		}
		if time.Now().After(deadline) {
			return errors.New(timeoutMsg(pid, opts.address, opts.timeout, spec.logPath) + "\n" + appendedLog(spec.logPath, logOffset))
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("interrupted: zbotd %d is still running (log: %s): %w", pid, spec.logPath, ctx.Err())
		case <-time.After(pollEvery):
		}
	}
}

// exitedMsg and timeoutMsg are the two failure reports — factored so
// their shapes are unit-tested.
func exitedMsg(code int, address, tail string) string {
	return fmt.Sprintf("zbotd exited with status %d before answering at %s\n%s", code, address, tail)
}

func timeoutMsg(pid int, address string, d time.Duration, logPath string) string {
	log := "no log: the daemon ran in the foreground"
	if logPath != "" {
		log = "log: " + logPath
	}
	return fmt.Sprintf("zbotd %d has not answered at %s within %s; it is still running (%s)", pid, address, d, log)
}

// exitCode reads a Wait result: 0 for a clean exit, the code for an
// exit, -1 for any other failure (a signal, an I/O error).
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// stopDaemon: SIGTERM (the daemon's graceful shutdown), a bounded wait,
// then SIGKILL, through the child's process handle — a FOREGROUND child
// shares this process's group, so a group signal by pid would miss it.
// Returns the reaped exit status.
func stopDaemon(proc *os.Process, done <-chan error) int {
	if err := terminateProcess(proc); err != nil {
		fmt.Fprintln(os.Stderr, "zbot: stopping the daemon:", err) // best-effort: the Kill below is the fallback
	}
	var err error
	select {
	case err = <-done:
	case <-time.After(stopGrace):
		if kerr := proc.Kill(); kerr != nil && !errors.Is(kerr, os.ErrProcessDone) {
			if _, perr := fmt.Fprintln(os.Stderr, "zbot: killing the daemon:", kerr); perr != nil {
				return -1 // stderr is gone; the status is the least of it
			}
		}
		err = <-done
	}
	return exitCode(err)
}

// appendedLog returns the lines THIS run appended to the log (the file is
// append-only across runs; the previous run's death log is not ours).
func appendedLog(path string, offset int64) string {
	if path == "" {
		return "(no log: the daemon ran in the foreground)\n"
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Sprintf("(no log at %s: %v)\n", path, err)
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return fmt.Sprintf("(cannot read %s: %v)\n", path, err)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return fmt.Sprintf("(cannot read %s: %v)\n", path, err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	note := ""
	if offset > 0 {
		note = fmt.Sprintf(" (+ earlier runs' %d bytes in %s)\n", offset, path)
	}
	if len(lines) > logTailLines {
		shown := lines[len(lines)-logTailLines:]
		return fmt.Sprintf("--- the last %d lines this run appended%s\n%s\n", len(shown), note, strings.Join(shown, "\n"))
	}
	return fmt.Sprintf("--- appended this run%s\n%s\n", note, strings.Join(lines, "\n"))
}

func verdict(ready bool, address string) string {
	if ready {
		return "it was stopped"
	}
	return "answering at " + address
}

func newDaemonStatusCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "The daemon's health at the expected address (exit 1 when it does not answer)",
		Args:  cobra.NoArgs,
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, _ []string, a API) error {
			h, err := a.Health(ctx)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "zbotd %s · %s · version %s at %s\n", h.Status, h.Service, h.Version, a.Address()); err != nil {
				return err
			}
			if h.Memory == nil {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "memory embeddings: unknown (this daemon's health does not report the producer)")
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "memory embeddings "+memoryLine(string(h.Memory.Embeddings.Producer), string(h.Memory.Embeddings.Reason), h.Memory.Embeddings.Model, h.Memory.Embeddings.Pending))
			return err
		}),
	}
}

func newDaemonStopCmd(api apiProvider) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop the daemon through the contract (POST /api/admin/shutdown), then wait until it stops answering",
		Args:  cobra.NoArgs,
	}
	cmd.Flags().String("token", "", "the daemon's server.api_token, when it sets one (default: $ZBOT_TOKEN)")
	cmd.RunE = runE(api, func(ctx context.Context, cmd *cobra.Command, _ []string, a API) error {
		token, err := flagString(cmd, "token")
		if err != nil {
			return usageError{err}
		}
		if token == "" {
			token = os.Getenv("ZBOT_TOKEN")
		}
		timeout, err := cmd.Flags().GetDuration("timeout")
		if err != nil {
			return usageError{err}
		}
		if err := a.Shutdown(ctx, token); err != nil {
			var ae *APIError
			if errors.As(err, &ae) && (ae.Status == http.StatusUnauthorized || ae.Code == "token_required") {
				return fmt.Errorf("%w (pass --token, or set ZBOT_TOKEN)", err)
			}
			return err
		}
		if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "zbotd acknowledged; waiting for it to stop answering …"); err != nil {
			return err
		}
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			if _, err := a.Health(ctx); err != nil {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "zbotd stopping (no longer answering) at %s\n", a.Address())
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pollEvery):
			}
		}
		return fmt.Errorf("zbotd is still answering at %s after %s (an open event stream can hold the process to its shutdown grace)", a.Address(), timeout)
	})
	return cmd
}

// memoryLine phrases the producer's state for `daemon status` (the
// contract's reason codes, not free text): the hint names the command.
func memoryLine(producer, reason, model string, pending int64) string {
	if producer == "on" {
		return fmt.Sprintf("on (%s) · %d pending", model, pending)
	}
	hint := "run `zbot daemon setup`"
	switch reason {
	case "init_failed":
		hint = "the model failed to load — run `zbot daemon setup` again"
	case "no_model":
		hint = "no embedding model is configured (alaya.embedding.model)"
	}
	return fmt.Sprintf("off — %s; %s", reason, hint)
}
