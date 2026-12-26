//go:build windows

package sidecar

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// childLifetime owns the entire Windows process tree. EOF on the private
// stdin pipe asks the daemon to drain; closing the job kills stragglers.
type childLifetime struct {
	input  io.WriteCloser
	job    windows.Handle
	closed sync.Once
}

func (c *childLifetime) prepare(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	c.input = input
	cmd.Env = append(cmd.Environ(), "KARTA_DESKTOP_PARENT_PIPE=1")
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	c.job = job
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	return err
}

func (c *childLifetime) started(cmd *exec.Cmd) error {
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(c.job, process); err != nil {
		return fmt.Errorf("own product process tree: %w", err)
	}
	return nil
}

func (c *childLifetime) terminate(_ *os.Process) error {
	return c.input.Close()
}

func (c *childLifetime) force(p *os.Process) error {
	// Release the job before Wait drains pipes inherited by descendants.
	c.close()
	return kill(p)
}

func (c *childLifetime) close() {
	c.closed.Do(func() {
		if c.input != nil {
			_ = c.input.Close()
		}
		if c.job != 0 {
			_ = windows.CloseHandle(c.job)
		}
	})
}
