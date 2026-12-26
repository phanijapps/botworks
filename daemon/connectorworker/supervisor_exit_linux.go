package connectorworker

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
)

func automaticResumeSupported() bool   { return true }
func managedSupervisorSupported() bool { return true }

// Observe exit without reaping the group leader. Until Wait, its PID cannot
// be reused, so signaling the owned process group cannot hit another group.
func superviseWorkerExit(command *exec.Cmd, lost <-chan struct{}) int {
	observed := make(chan error, 1)
	go func() {
		var info unix.Siginfo
		for {
			err := unix.Waitid(unix.P_PID, command.Process.Pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
			if !errors.Is(err, unix.EINTR) {
				observed <- err
				return
			}
		}
	}()
	stopped := false
	select {
	case err := <-observed:
		if err != nil {
			// No verified group identity remains. Avoid signaling a numeric PID.
			if err := command.Wait(); err != nil {
				return 1
			}
			return 1
		}
	case <-lost:
		stopped = true
	}
	if err := killManagedGroup(command); err != nil && !errors.Is(err, os.ErrProcessDone) {
		if err := command.Wait(); err != nil {
			return 1
		}
		return 1
	}
	if err := command.Wait(); err != nil && !stopped {
		return 1
	}
	return 0
}
