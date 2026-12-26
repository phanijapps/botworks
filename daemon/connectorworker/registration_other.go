//go:build !unix && !windows

package connectorworker

import "os"

func privateRegistration(_ *os.File, _ os.FileInfo) bool {
	// Fail closed until this platform has an owner-only ACL check.
	return false
}
