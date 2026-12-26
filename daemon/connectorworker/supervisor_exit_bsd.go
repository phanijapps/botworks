//go:build darwin || freebsd || openbsd || netbsd || dragonfly

package connectorworker

import (
	"errors"
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

func automaticResumeSupported() bool   { return false }
func managedSupervisorSupported() bool { return true }

// Observe process exit before reaping the group leader. Manual launches
// retain group cleanup on these platforms. Automatic recovery remains
// disabled until the platform's full lifecycle conformance is exercised.
func superviseWorkerExit(command *exec.Cmd, lost <-chan struct{}) int {
	queue, err := unix.Kqueue()
	if err != nil {
		return stopBSDWorker(command, false)
	}
	defer unix.Close(queue)
	change := unix.Kevent_t{}
	unix.SetKevent(&change, command.Process.Pid, unix.EVFILT_PROC, unix.EV_ADD|unix.EV_ONESHOT)
	change.Fflags = unix.NOTE_EXIT
	if _, err := unix.Kevent(queue, []unix.Kevent_t{change}, nil, nil); err != nil {
		// The leader is still our unreaped child, including if it already exited.
		return stopBSDWorker(command, errors.Is(err, unix.ESRCH))
	}
	observed := make(chan error, 1)
	go func() {
		events := make([]unix.Kevent_t, 1)
		for {
			_, err := unix.Kevent(queue, nil, events, nil)
			if !errors.Is(err, unix.EINTR) {
				observed <- err
				return
			}
		}
	}()
	select {
	case err := <-observed:
		return stopBSDWorker(command, err == nil)
	case <-lost:
		return stopBSDWorker(command, true)
	}
}

func stopBSDWorker(command *exec.Cmd, expected bool) int {
	if err := killManagedGroup(command); err != nil && !errors.Is(err, os.ErrProcessDone) {
		if err := command.Wait(); err != nil {
			return 1
		}
		return 1
	}
	if err := command.Wait(); err != nil && !expected {
		return 1
	}
	if !expected {
		return 1
	}
	return 0
}
