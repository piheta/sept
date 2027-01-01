//go:build !darwin && !windows

package desktop

// AllowPopouts is only needed on a Mac.
func AllowPopouts() {
	// WebKitGTK opens no windows.
}

func (d *Desktop) keepOnTop(bool) {
	// There are none.
}
