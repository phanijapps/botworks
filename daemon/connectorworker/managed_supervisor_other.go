//go:build !unix

package connectorworker

import (
	"context"
	"errors"
	"os/exec"
)

var errWorkerOwned = errors.New("managed worker ownership unsupported")

func supervisorCommand(context.Context, string, string, *exec.Cmd) (*exec.Cmd, func(), func(), error) {
	return nil, nil, nil, ErrActivationUnsupported
}

// RunManagedSupervisor is unavailable on platforms without managed workers.
func RunManagedSupervisor([]string) int { return 1 }
func automaticResumeSupported() bool    { return false }
