package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"
)

// `zbot daemon setup` runs `zbotd --setup` as an attached child — the
// second binary-running command beside `daemon start` (memory-recall-
// embeddings D-MR3, G1 P0): the setup itself lives in the daemon binary,
// which already owns the home, the model and the runtime; the CLI stays
// contract-only (rule 5.5b: no alaya/config import here). The child
// streams its own output and its exit status is ours.

// runSetupChild spawns the daemon binary with --setup; a variable so the
// tests stand in for the child (no daemon, no network).
var runSetupChild = func(cmd *cobra.Command, opts startOpts) error {
	spec := childSpecFor(opts.home, true)
	args := append([]string{"--setup"}, spec.args...)
	c := exec.Command(opts.bin, args...) // never CommandContext: its cancel is SIGKILL
	c.Env = append(os.Environ(), spec.env...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, cmd.OutOrStdout(), cmd.ErrOrStderr()
	if err := c.Start(); err != nil {
		return fmt.Errorf("start %s: %w", opts.bin, err)
	}
	if err := c.Wait(); err != nil {
		return fmt.Errorf("zbotd --setup exited with status %d: %w", exitCode(err), err)
	}
	return nil
}

func newDaemonSetupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Run the daemon's one-time setup (the embedding model and its runtime, fetched once under its home — the daemon itself never downloads)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts, err := setupOptsFrom(cmd)
			if err != nil {
				return err
			}
			return runSetupChild(cmd, opts)
		},
	}
}

// setupOptsFrom is `daemon setup`'s slice of the options: the home (if
// given — the daemon resolves its own otherwise) and the binary. No
// detached-mode guard (setup never detaches, writes no log), no address,
// no timeout (G2 P1-1: the start guard refused the documented bare
// `zbot daemon setup`).
func setupOptsFrom(cmd *cobra.Command) (startOpts, error) {
	home, err := flagString(cmd, "home")
	if err != nil {
		return startOpts{}, usageError{err}
	}
	bin, err := flagString(cmd, "daemon")
	if err != nil {
		return startOpts{}, usageError{err}
	}
	home, err = normalizeHome(home)
	if err != nil {
		return startOpts{}, usageError{err}
	}
	bin, err = resolveDaemonBin(bin)
	if err != nil {
		return startOpts{}, err
	}
	return startOpts{home: home, bin: bin, foreground: true}, nil
}

// resolveDaemonBin finds the daemon binary: --daemon PATH; else the
// product binary beside this one (task build:agent-jk and task build:cli
// both write agent-jk/bin/ — the product is the default because it has
// wards and the UI); else agent-jk, then zbotd, on PATH.
func resolveDaemonBin(bin string) (string, error) {
	if bin == "" {
		if self, err := os.Executable(); err == nil {
			for _, name := range []string{"agent-jk", "zbotd"} {
				if p := filepath.Join(filepath.Dir(self), name); p != self {
					if _, err := os.Stat(p); err == nil {
						return p, nil
					}
				}
			}
		}
		for _, name := range []string{"agent-jk", "zbotd"} {
			if p, err := exec.LookPath(name); err == nil {
				return p, nil
			}
		}
		return "", fmt.Errorf("agent-jk/zbotd not found beside the CLI or on PATH: %w (pass --daemon PATH — %s)", exec.ErrNotFound, buildHint)
	}
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("--daemon %s: %w — %s", bin, err, buildHint)
	}
	return bin, nil
}
