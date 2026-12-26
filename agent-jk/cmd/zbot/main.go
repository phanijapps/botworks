// Command zbot is Karta's terminal client: a contract-only view of the
// zbotd daemon. It reaches the daemon through the generated client
// (zbot/daemon/apiclient) and its SSE decoder only — never a file under the
// daemon's home — and formats what the contract answers (no derivation).
// The lifecycle commands (daemon start|status) are in lifecycle.go.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// defaultAddress is the daemon's documented default bind — a constant
// here, never read from the contract or the daemon's configuration.
const defaultAddress = "http://127.0.0.1:8787"

func main() {
	root := NewRootCmd()
	err := root.Execute()
	if err == nil {
		return
	}
	if errors.Is(err, errInterrupted) {
		os.Exit(130) // Ctrl-C during `watch`
	}
	fmt.Fprintln(os.Stderr, "zbot:", err.Error())
	if isUsageError(err) {
		fmt.Fprint(os.Stderr, root.UsageString())
		os.Exit(2)
	}
	os.Exit(1)
}

// usageError marks argument/flag failures (exit 2) apart from daemon and
// transport failures (exit 1).
type usageError struct{ err error }

func (u usageError) Error() string { return u.err.Error() }
func (u usageError) Unwrap() error { return u.err }

func isUsageError(err error) bool {
	var u usageError
	if errors.As(err, &u) {
		return true
	}
	// Cobra's "unknown command" / "unknown flag" arrive unwrapped.
	msg := err.Error()
	return strings.HasPrefix(msg, "unknown command") || strings.HasPrefix(msg, "unknown flag") || strings.HasPrefix(msg, "accepts ")
}
