package desktop

import (
	"log/slog"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// SquareCorners tells whether the system leaves the corners of windows square, as Windows 10 does.
// Then the pages round them, and a window needs to go without its shadow, which is a square one.
func SquareCorners() bool { return windows.RtlGetVersion().BuildNumber < 22000 }

// roundCorners does that, where it's needed. The window gets its colour back while its page is gone.
func roundCorners(window *application.WebviewWindow, colour application.RGBA) bool {
	if !SquareCorners() {
		return false
	}
	err := application.InvokeSyncWithError(func() error {
		// A page that Wails brings back asks again. Sometimes it can't, and nobody would see the window.
		if err := whenPageFails(window, func() { _ = paint(window, colour, false) }); err != nil {
			return err
		}
		return paint(window, application.NewRGBA(0, 0, 0, 0), true)
	})
	if err != nil {
		slog.Warn("round the corners of a window", "error", err)
	}
	return err == nil
}

// paint gives a window the colour behind its page, and makes it see-through or not. Windows clears it
// at once, or it could wipe away what the page has drawn by then.
func paint(window *application.WebviewWindow, colour application.RGBA, through bool) error {
	return application.InvokeSyncWithError(func() error {
		handle := w32.HWND(window.NativeWindow())
		if err := seeThrough(handle, through); err != nil {
			return err
		}
		window.SetBackgroundColour(colour)
		w32.RedrawWindow(handle, nil, 0, w32.RDW_INVALIDATE|w32.RDW_ERASE|w32.RDW_ERASENOW)
		return nil
	})
}

var blurBehind = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmEnableBlurBehindWindow")

// seeThrough has Windows mind how much each point of a window covers, by asking for a blur behind none
// of it. What only has black behind the page is see-through then. Wails can make a window without
// anything behind the page, but that stays invisible if the page is drawn without a graphics card.
func seeThrough(window w32.HWND, on bool) error {
	none := w32.CreateRectRgn(0, 0, -1, -1)
	defer w32.DeleteObject(w32.HGDIOBJ(none))
	about := struct {
		given     uint32 // which of the others count: 1 is for on, and 2 for where
		on        int32
		where     w32.HRGN
		maximised int32
	}{given: 1}
	if on {
		about.given, about.on, about.where = 1|2, 1, none
	}
	code, _, _ := blurBehind.Call(window, uintptr(unsafe.Pointer(&about)))
	return failed(code)
}
