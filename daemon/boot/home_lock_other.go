//go:build !unix && !windows

package boot

import (
	"errors"
	"os"
)

func tryHomeLock(_ *os.File) error {
	return errors.New("exclusive daemon home ownership unsupported")
}
