//go:build windows

package apiconformance

import (
	"errors"
	"os/exec"
)

var errUnsupported = errors.New("apiconformance: the fixture needs a POSIX process group (not supported on Windows)")

// The suite runs the daemon as a POSIX process group; on Windows the
// fixture reports itself unsupported rather than half-working.
func setProcessGroup(*exec.Cmd) {}
func killGroup(pid int) error   { return errUnsupported }
