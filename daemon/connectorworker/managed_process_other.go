//go:build !unix

package connectorworker

import (
	"os"
	"os/exec"
)

func managedRuntimeSupported() bool      { return false }
func manageProcessGroup(_ *exec.Cmd)     {}
func killManagedGroup(_ *exec.Cmd) error { return os.ErrProcessDone }
