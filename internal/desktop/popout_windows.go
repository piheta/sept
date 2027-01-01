package desktop

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// AllowPopouts is only needed on a Mac.
func AllowPopouts() {
	// WebView2 opens windows by itself. They have its own title bar, which can't be taken off:
	// it draws that inside of the window. Only a window of our own could go without, and Wails has
	// no way to give WebView2 one.
}

// keeping counts the calls of keepOnTop, so that a newer one ends those before it.
var keeping atomic.Int64

// keepOnTop goes by the windows of WebView2's own process, as it tells nobody which it opened. A new
// one takes a moment to appear.
func (d *Desktop) keepOnTop(on bool) {
	if d.window == nil {
		return
	}
	call, view := keeping.Add(1), w32.HWND(d.window.NativeWindow())
	if view == 0 {
		return // or it would be about the windows of all apps
	}
	go func() {
		for range 30 {
			if keeping.Load() != call {
				return
			}
			for _, window := range popouts(view) {
				putOnTop(window, on)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
}

// popouts are the windows that belong to the process of the page in our window.
func popouts(view w32.HWND) []w32.HWND {
	_, ours := w32.GetWindowThreadProcessId(view)
	pages := map[int]bool{}
	for _, part := range windowsIn(view) {
		if _, process := w32.GetWindowThreadProcessId(part); process != ours {
			pages[process] = true
		}
	}
	var found []w32.HWND
	for _, window := range windowsIn(0) {
		_, process := w32.GetWindowThreadProcessId(window)
		// Menus and tips belong to another window.
		if pages[process] && w32.IsWindowVisible(window) && w32.GetWindow(window, w32.GW_OWNER) == 0 {
			found = append(found, window)
		}
	}
	return found
}

// raised are the windows that we put on top. WebView2 has one that is there by itself: the bar that
// says that a screen is shared.
var raised sync.Map

func putOnTop(window w32.HWND, on bool) {
	if on == (w32.GetWindowLong(window, w32.GWL_EXSTYLE)&w32.WS_EX_TOPMOST != 0) {
		return
	}
	after := w32.HWND_TOPMOST
	if on {
		raised.Store(window, true)
	} else if _, ours := raised.LoadAndDelete(window); ours {
		after = w32.HWND_NOTOPMOST
	} else {
		return
	}
	w32.SetWindowPos(window, after, 0, 0, 0, 0,
		w32.SWP_NOMOVE|w32.SWP_NOSIZE|w32.SWP_NOACTIVATE|w32.SWP_ASYNCWINDOWPOS)
}

// The system lists windows by calling back, and Go never frees such a callback. So there is one.
var (
	listing sync.Mutex
	listed  []w32.HWND
	list    = windows.NewCallback(func(window w32.HWND, _ uintptr) uintptr {
		listed = append(listed, window)
		return 1 // go on
	})
)

// windowsIn lists all that a window consists of, or with 0 the windows of all apps.
func windowsIn(window w32.HWND) []w32.HWND {
	listing.Lock()
	defer listing.Unlock()
	listed = nil
	windows.EnumChildWindows(windows.HWND(window), list, nil)
	return listed
}
