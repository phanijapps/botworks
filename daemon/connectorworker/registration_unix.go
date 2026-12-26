//go:build unix

package connectorworker

import (
	"os"
	"syscall"
)

func privateRegistration(_ *os.File, info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && uint32(stat.Uid) == uint32(os.Geteuid()) && info.Mode().Perm()&0o077 == 0
}
