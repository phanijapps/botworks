//go:build !unix

package wardtools

import "os"

func openWardSourcePolicy(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}
