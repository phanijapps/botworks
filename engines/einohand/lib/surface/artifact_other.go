//go:build !unix

package surface

import "os"

func singleLink(_ os.FileInfo) bool { return false }
