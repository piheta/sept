package desktop

import "testing"

// Wails doesn't know that we add to its delegate, so a newer Wails could take that away.
func TestPageCanOpenWindows(t *testing.T) {
	New(nil, nil).prepareWindows()
	if !opensWindows() {
		t.Fatal("the delegate of a Wails window doesn't open windows for the page: see popout_darwin.go")
	}
}
