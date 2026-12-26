//go:build !unix

package registry

import "os"

func openSoulFile(root *os.Root, path string) (*os.File, error) {
	return root.Open(path)
}
