//go:build unix

package connectorworker

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func managedRuntimeSupported() bool { return managedSupervisorSupported() }

func manageProcessGroup(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return killManagedGroup(command) }
}

func killManagedGroup(command *exec.Cmd) error {
	if command.Process == nil {
		return os.ErrProcessDone
	}
	if err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL); errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	} else {
		return err
	}
}
