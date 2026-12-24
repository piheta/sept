package update

import (
	"errors"
	"os/exec"

	"golang.org/x/sys/unix"
)

func swap(a, b string) error {
	err := unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, b, unix.RENAME_EXCHANGE)
	if errors.Is(err, unix.EINVAL) { // how some file systems say that they can't
		return errors.ErrUnsupported
	}
	return err
}

func trust(string) error { return nil }
func ours(string) bool   { return true } // its folder decides
func hide(string)        {}              // the name does that
func opens(string) bool  { return true }

func opening(app string, args []string, _ bool) *exec.Cmd { return exec.Command(app, args...) }
