package boot

import (
	"errors"
	"os"
)

// lockDaemonHome holds exclusive ownership before bootstrap or orphan recovery.
func lockDaemonHome(home string) (*os.File, error) {
	if err := os.MkdirAll(home, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	const name = ".daemon.lock"
	if info, err := root.Lstat(name); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("daemon home lock is not a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	file, err := root.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = tryHomeLock(file); err != nil {
		_ = file.Close()
		return nil, errors.New("daemon home already in use or unavailable")
	}
	return file, nil
}
