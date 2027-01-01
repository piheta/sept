package desktop

import (
	"runtime"
	"slices"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

func TestWindowGoesOnTop(t *testing.T) {
	runtime.LockOSThread() // which a window belongs to
	defer runtime.UnlockOSThread()
	open := func(ex, style uint, in w32.HWND) w32.HWND {
		class := windows.StringToUTF16Ptr("STATIC")
		window := w32.CreateWindowEx(ex, class, nil, style, 0, 0, 100, 100, in, 0, 0, nil)
		if window == 0 {
			t.Fatal("couldn't make a window")
		}
		return window
	}
	window := open(0, w32.WS_OVERLAPPEDWINDOW, 0)
	defer w32.DestroyWindow(window)
	if part := open(0, w32.WS_CHILD, window); !slices.Contains(windowsIn(window), part) {
		t.Error("the part of a window isn't listed")
	}
	if !slices.Contains(windowsIn(0), window) {
		t.Error("the window isn't listed")
	}
	onTop := func(window w32.HWND) bool {
		return w32.GetWindowLong(window, w32.GWL_EXSTYLE)&w32.WS_EX_TOPMOST != 0
	}
	other := open(w32.WS_EX_TOPMOST, w32.WS_OVERLAPPEDWINDOW, 0)
	defer w32.DestroyWindow(other)
	for _, on := range []bool{true, false} {
		putOnTop(window, on)
		putOnTop(other, on)
		if top := onTop(window); top != on {
			t.Errorf("on top: %v, want %v", top, on)
		}
		if !onTop(other) {
			t.Error("a window that was on top by itself no longer is")
		}
	}
}
