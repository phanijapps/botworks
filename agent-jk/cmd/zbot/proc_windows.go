//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// signalNotify: the console delivers Ctrl-C to the whole group — the
// daemon gets it directly; the context lets the command report and exit.
func signalNotify(parent context.Context, sig os.Signal) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, sig)
}

func setNewSession(*exec.Cmd) error { return errDetachedUnsupported }

func killGroup(pid int) error {
	if p, err := os.FindProcess(pid); err != nil {
		return err
	} else if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

// terminateProcess: the console already delivered Ctrl-C to the group.
func terminateProcess(*os.Process) error { return nil }
