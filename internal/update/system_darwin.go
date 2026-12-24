package update

import (
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/semver"
	"golang.org/x/sys/unix"
)

func swap(a, b string) error {
	return unix.RenamexNp(a, b, unix.RENAME_SWAP) // not supported by some external disks
}

// trust takes a verified update out of quarantine. macOS puts everything there that we
// save, and would then refuse to open it without asking.
func trust(path string) error {
	if err := unix.Lremovexattr(path, "com.apple.quarantine"); err != nil && !errors.Is(err, unix.ENOATTR) {
		return err
	}
	return nil
}

// ours tells whether we may move the app. Its folder has to allow that as well, which it
// doesn't if someone else on this Mac installed it.
func ours(app string) bool { return unix.Access(app, unix.W_OK) == nil }

func hide(string) {} // the name does that

// opens tells whether macOS opens an app of ours. It refuses one that wants a newer system,
// even if its program runs.
func opens(app string) bool {
	wants, err := exec.Command("/usr/bin/plutil", "-extract", "LSMinimumSystemVersion", "raw", filepath.Join(app, "Contents", "Info.plist")).Output()
	if err != nil {
		return true // it takes any
	}
	has, err := unix.Sysctl("kern.osproductversion")
	return err != nil || semver.Compare("v"+has, "v"+strings.TrimSpace(string(wants))) >= 0
}

// opening is what opens an app. If it should wait, it ends when the app does.
func opening(app string, args []string, wait bool) *exec.Cmd {
	if filepath.Ext(app) != ".app" {
		return exec.Command(app, args...)
	}
	open := []string{"-n"}
	if wait {
		open = append(open, "-W")
	}
	if slices.Contains(args, Background) {
		open = append(open, "-g") // leaves the focus where it is
	}
	return exec.Command("/usr/bin/open", slices.Concat(open, []string{app, "--args"}, args)...)
}
