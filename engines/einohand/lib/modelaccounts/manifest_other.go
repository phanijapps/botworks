//go:build !unix

package modelaccounts

import "os"

func openManifestFile(root *os.Root) (*os.File, error) {
	return root.Open(manifestName)
}
