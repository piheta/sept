//go:build !windows

package update

import (
	"log/slog"
	"os"
	"os/exec"
	"syscall"
)

func lock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

// launch starts a program that goes on when this one ends.
func launch(program string, args []string, in *os.File) error {
	cmd := exec.Command(program, args...)
	cmd.Stdin = in
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// become goes on as the version that has taken the place of this one. To the system it is
// still the same start, so a Mac also tells it whether that was at login.
func (p place) become() {
	err := syscall.Exec(p.app+p.inside, os.Args, os.Environ())
	slog.Error("go on as another version", "error", err)
}
