//go:build !windows

package sidecar

import (
	"os"
	"syscall"
)

// terminate asks the product to shut down the way the daemon understands
// (it drains and exits on SIGTERM); Windows has no such signal, so there
// the product is killed outright.
func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
