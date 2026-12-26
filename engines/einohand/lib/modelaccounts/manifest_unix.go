//go:build unix

package modelaccounts

import (
	"os"
	"syscall"
)

func openManifestFile(root *os.Root) (*os.File, error) {
	return root.OpenFile(manifestName, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
}
