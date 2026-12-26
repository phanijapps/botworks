//go:build unix

package wardtools

// setupGroupKill arms whole-group termination for a ward shell command
// (unix): the command leads its own process group; cancellation kills
// the group, so backgrounded descendants die with the bound.
import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func setupGroupKill(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		// Kill the whole group first so backgrounded descendants die with
		// the bound; then the leader itself. A leader already gone is not
		// an error: per os/exec's contract, returning an error that WRAPS
		// os.ErrProcessDone lets Wait return the command's usual status,
		// whereas a bare "process already finished" makes Wait return the
		// Cancel error instead — which is how a timed-out ward shell call
		// hung a research run for 27 minutes with no result (2026-12-01).
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) //nolint:errcheck // best-effort group kill
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
		return os.ErrProcessDone
	}
}
