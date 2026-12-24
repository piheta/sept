package update

import (
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// swap would need a program that isn't running.
func swap(string, string) error { return errors.ErrUnsupported }

func trust(string) error { return nil }
func ours(string) bool   { return true } // its folder decides
func opens(string) bool  { return true }

func lock(f *os.File) error {
	const how = windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY
	return windows.LockFileEx(windows.Handle(f.Fd()), how, 0, 1, 0, new(windows.Overlapped))
}

func hide(dir string) {
	if name, err := windows.UTF16PtrFromString(dir); err == nil {
		windows.SetFileAttributes(name, windows.FILE_ATTRIBUTE_HIDDEN)
	}
}

func opening(app string, args []string, _ bool) *exec.Cmd { return exec.Command(app, args...) }

// launch starts a program that goes on when this one ends. Whatever opened Sept may put it
// in a job that ends with it, and may not allow leaving that.
func launch(program string, args []string, in *os.File) (err error) {
	for _, leave := range []uint32{windows.CREATE_BREAKAWAY_FROM_JOB, 0} {
		cmd := exec.Command(program, args...)
		cmd.Stdin = in
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP | leave,
		}
		if err = cmd.Start(); err == nil {
			return nil
		}
	}
	return err
}

// become goes on as the version that has taken the place of this one.
func (p place) become() {
	if err := p.reopen(os.Args[1:]); err != nil {
		slog.Error("go on as another version", "error", err)
		return
	}
	os.Exit(0)
}
