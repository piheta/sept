//go:build !darwin

package desktop

// AllowPopouts does nothing here: WebView2 opens windows by itself, and WebKitGTK none.
func AllowPopouts() {}
