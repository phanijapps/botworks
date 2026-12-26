//go:build !windows

package sidecar

import (
	"os"
	"os/exec"
	"syscall"
)

type childLifetime struct{}

func (*childLifetime) prepare(_ *exec.Cmd) error { return nil }
func (*childLifetime) started(_ *exec.Cmd) error { return nil }
func (*childLifetime) close()                    {}

// terminate asks the product to drain and exit on SIGTERM.
func (*childLifetime) terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }

func (*childLifetime) force(p *os.Process) error { return kill(p) }
