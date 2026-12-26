//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// signalNotify: a context Ctrl-C cancels (the attached mode's stop).
func signalNotify(parent context.Context, sig os.Signal) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, sig)
}

// setNewSession puts the daemon in its own session and process group: it
// survives the terminal, and stopDaemon signals exactly it (pid = pgid).
func setNewSession(c *exec.Cmd) error {
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return nil
}

func killGroup(pid int) error { return syscall.Kill(-pid, syscall.SIGKILL) }

// terminateProcess is the graceful signal for a direct child (foreground).
func terminateProcess(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
