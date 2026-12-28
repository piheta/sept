//go:build !darwin

package desktop

// AllowPopouts is only needed on a Mac.
func AllowPopouts() {
	// WebView2 opens windows by itself, and WebKitGTK none.
}
