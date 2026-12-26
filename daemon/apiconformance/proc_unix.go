//go:build !windows

package apiconformance

import (
	"os/exec"
	"syscall"
)

// setProcessGroup puts the daemon in its own process group so Stop can
// signal it (and nothing else).
func setProcessGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killGroup signals the whole group (the negative pid).
func killGroup(pid int) error { return syscall.Kill(-pid, syscall.SIGTERM) }
