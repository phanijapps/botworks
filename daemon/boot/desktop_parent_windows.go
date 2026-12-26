//go:build windows

package boot

import (
	"io"
	"os"
)

// The desktop supplies an inherited pipe only for its own launched product.
// EOF requests the same cancellation and drain as SIGTERM on Unix.
func watchDesktopParent(stop func()) {
	if os.Getenv("KARTA_DESKTOP_PARENT_PIPE") != "1" {
		return
	}
	if err := os.Unsetenv("KARTA_DESKTOP_PARENT_PIPE"); err != nil {
		return
	}
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		stop()
	}()
}
