//go:build unix && !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package connectorworker

import "os/exec"

func automaticResumeSupported() bool   { return false }
func managedSupervisorSupported() bool { return false }

func superviseWorkerExit(_ *exec.Cmd, _ <-chan struct{}) int { return 1 }
