//go:build unix

package connectorworker

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

var errWorkerOwned = errors.New("previous managed worker still owns its launch")

// supervisorCommand holds a connection lock across the child lifetime, even
// if the daemon dies. The private pipe closes with the daemon, causing the
// guardian to kill the worker group and reap its leader.
func supervisorCommand(ctx context.Context, home, id string, worker *exec.Cmd) (*exec.Cmd, func(), func(), error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, nil, nil, err
	}
	defer root.Close()
	dir := filepath.Join("data", "connectors", "runtime", "locks")
	if err := root.MkdirAll(dir, 0700); err != nil {
		return nil, nil, nil, err
	}
	handle, err := openPrivate(root, dir, true)
	if err != nil {
		return nil, nil, nil, err
	}
	_ = handle.Close()
	lockPath := filepath.Join(dir, id+".lock")
	if info, err := root.Lstat(lockPath); err == nil && (!info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0) {
		return nil, nil, nil, errRegistration
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, err
	}
	lock, err := root.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = lock.Close()
		return nil, nil, nil, errWorkerOwned
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		_ = lock.Close()
		return nil, nil, nil, err
	}
	release := func() { _ = reader.Close(); _ = lock.Close() }
	stop := func() { _ = writer.Close() }
	executable, err := os.Executable()
	if err != nil {
		release()
		stop()
		return nil, nil, nil, err
	}
	args := append([]string{"__connector_supervisor", worker.Path}, worker.Args[1:]...)
	command := exec.CommandContext(ctx, executable, args...)
	command.Dir, command.Env = worker.Dir, worker.Env
	command.Stdin, command.Stdout, command.Stderr = worker.Stdin, io.Discard, io.Discard
	command.ExtraFiles = []*os.File{reader, lock}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { stop(); return nil }
	command.WaitDelay = 5 * time.Second
	return command, release, stop, nil
}

// RunManagedSupervisor is the private child mode of the daemon executable.
func RunManagedSupervisor(args []string) int {
	if len(args) == 0 {
		return 1
	}
	parent := os.NewFile(3, "connector-owner-pipe")
	lock := os.NewFile(4, "connector-worker-lock")
	defer parent.Close()
	defer lock.Close()
	if _, err := parent.Stat(); err != nil {
		return 1
	}
	if _, err := lock.Stat(); err != nil {
		return 1
	}
	command := exec.Command(args[0], args[1:]...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, io.Discard, io.Discard
	command.ExtraFiles = []*os.File{lock}
	manageProcessGroup(command)
	command.Cancel = nil
	if err := command.Start(); err != nil {
		return 1
	}
	lost := make(chan struct{})
	go func() {
		// EOF or a read failure both mean the daemon owner is gone.
		if _, err := io.Copy(io.Discard, parent); err != nil {
			close(lost)
			return
		}
		close(lost)
	}()
	return superviseWorkerExit(command, lost)
}
