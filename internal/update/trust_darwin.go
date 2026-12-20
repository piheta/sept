package update

import (
	"errors"
	"io/fs"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// trust takes a verified update out of quarantine. macOS puts everything there
// that we save, and would then refuse to open it without asking.
func trust(path string) error {
	return filepath.WalkDir(path, func(file string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := unix.Lremovexattr(file, "com.apple.quarantine"); err != nil && !errors.Is(err, unix.ENOATTR) {
			return err
		}
		return nil
	})
}
