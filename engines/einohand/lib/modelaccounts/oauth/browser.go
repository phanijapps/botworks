package oauth

import (
	"errors"
	"os/exec"
	"runtime"
	"time"
)

// openSystemBrowser receives the URL only inside the host process. Suppress
// launcher stdout/stderr and sanitize errors, which may otherwise include it.
func openSystemBrowser(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux", "freebsd", "openbsd", "netbsd":
		cmd = exec.Command("xdg-open", address)
	case "darwin":
		cmd = exec.Command("open", address)
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	default:
		return errors.New("system browser unavailable")
	}
	if err := cmd.Start(); err != nil {
		return errors.New("system browser unavailable")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			return errors.New("system browser unavailable")
		}
	case <-timer.C:
	}
	return nil
}
