package desktop

import (
	"runtime"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

func TestWindowGoesOnTop(t *testing.T) {
	runtime.LockOSThread() // which a window belongs to
	defer runtime.UnlockOSThread()
	class := windows.StringToUTF16Ptr("STATIC")
	window := w32.CreateWindowEx(0, class, nil, w32.WS_OVERLAPPEDWINDOW, 0, 0, 100, 100, 0, 0, 0, nil)
	if window == 0 {
		t.Fatal("couldn't make a window")
	}
	defer w32.DestroyWindow(window)
	for _, c := range []struct {
		to   w32.HWND
		want bool
	}{{w32.HWND_TOPMOST, true}, {w32.HWND_NOTOPMOST, false}} {
		raise(window, c.to)
		if on := w32.GetWindowLong(window, w32.GWL_EXSTYLE)&w32.WS_EX_TOPMOST != 0; on != c.want {
			t.Errorf("on top: %v, want %v", on, c.want)
		}
	}
}

func TestNewWindowsFindRoom(t *testing.T) {
	area := application.Rect{X: 1920, Y: 0, Width: 1920, Height: 1040} // the second screen, with a taskbar
	box := func(x, y, width, height int) application.Rect {
		return application.Rect{X: x, Y: y, Width: width, Height: height}
	}
	corner, middle := box(3344, 754, 480, 270), box(2400, 250, 960, 540)
	for _, c := range []struct {
		name   string
		size   application.Rect
		onTop  bool
		others []application.Rect
		want   application.Rect
	}{
		{"on top", corner, true, nil, corner},
		{"above another", corner, true, []application.Rect{corner}, box(3344, 468, 480, 270)},
		{"above two", corner, true, []application.Rect{box(3000, 300, 400, 400), box(3300, 700, 400, 200)}, box(3344, 14, 480, 270)},
		{"beside another", corner, true, []application.Rect{box(2000, 754, 480, 270)}, corner},
		{"without room above", corner, true, []application.Rect{box(1920, 100, 1920, 900)}, box(3344, 0, 480, 270)},
		{"in the middle", middle, false, nil, middle},
		{"where another was moved away", middle, false, []application.Rect{box(2000, 100, 960, 540)}, middle},
		{"over two others", middle, false, []application.Rect{middle, box(2433, 281, 960, 540)}, box(2464, 314, 960, 540)},
	} {
		if got := roomFor(area, c.size.Width, c.size.Height, c.onTop, c.others); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestWindowKeepsTheShapeOfItsPicture(t *testing.T) {
	area := w32.RECT{Right: 1920, Bottom: 1040}
	for _, c := range []struct {
		name     string
		edge     uintptr
		to, want w32.RECT // from 100, 100 to 740, 420
		scale    float64
	}{
		{"left", 1, w32.RECT{Left: 0, Top: 100, Right: 740, Bottom: 420}, w32.RECT{Left: 0, Top: 100, Right: 740, Bottom: 470}, 1},
		{"right", 2, w32.RECT{Left: 100, Top: 100, Right: 900, Bottom: 420}, w32.RECT{Left: 100, Top: 100, Right: 900, Bottom: 500}, 1},
		{"top", 3, w32.RECT{Left: 100, Top: 20, Right: 740, Bottom: 420}, w32.RECT{Left: 100, Top: 20, Right: 900, Bottom: 420}, 1},
		{"top left", 4, w32.RECT{Left: 0, Top: 90, Right: 740, Bottom: 420}, w32.RECT{Left: 0, Top: 50, Right: 740, Bottom: 420}, 1},
		{"top right", 5, w32.RECT{Left: 100, Top: 0, Right: 750, Bottom: 420}, w32.RECT{Left: 100, Top: 0, Right: 940, Bottom: 420}, 1},
		{"bottom", 6, w32.RECT{Left: 100, Top: 100, Right: 740, Bottom: 500}, w32.RECT{Left: 100, Top: 100, Right: 900, Bottom: 500}, 1},
		{"bottom left", 7, w32.RECT{Left: 90, Top: 100, Right: 740, Bottom: 520}, w32.RECT{Left: -100, Top: 100, Right: 740, Bottom: 520}, 1},
		{"bottom right", 8, w32.RECT{Left: 100, Top: 100, Right: 900, Bottom: 430}, w32.RECT{Left: 100, Top: 100, Right: 900, Bottom: 500}, 1},
		{"too small", 8, w32.RECT{Left: 100, Top: 100, Right: 110, Bottom: 110}, w32.RECT{Left: 100, Top: 100, Right: 370, Bottom: 235}, 1},
		{"too small, scaled", 8, w32.RECT{Left: 100, Top: 100, Right: 110, Bottom: 110}, w32.RECT{Left: 100, Top: 100, Right: 640, Bottom: 370}, 2},
		{"too large", 6, w32.RECT{Left: 100, Top: 100, Right: 740, Bottom: 1080}, w32.RECT{Left: 100, Top: 100, Right: 2020, Bottom: 1060}, 1},
	} {
		if got := resized(c.to, area, c.edge, 2, c.scale); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestWindowGetsAnotherShape(t *testing.T) {
	large, low := w32.RECT{Right: 1920, Bottom: 1040}, w32.RECT{Right: 1366, Bottom: 728}
	for _, c := range []struct {
		name            string
		area, box, want w32.RECT
		shape           float64
	}{
		{"higher", large, w32.RECT{Left: 400, Top: 200, Right: 1360, Bottom: 740}, w32.RECT{Left: 610, Top: 0, Right: 1150, Bottom: 960}, 9. / 16},
		{"and back", large, w32.RECT{Left: 610, Top: 0, Right: 1150, Bottom: 960}, w32.RECT{Left: 400, Top: 210, Right: 1360, Bottom: 750}, 16. / 9},
		{"without room", low, w32.RECT{Left: 200, Top: 100, Right: 1160, Bottom: 640}, w32.RECT{Left: 498, Top: 0, Right: 862, Bottom: 728}, 0.5},
		{"after it got half of the screen", large, w32.RECT{Right: 960, Bottom: 1040}, w32.RECT{Left: 0, Top: 227, Right: 1040, Bottom: 812}, 16. / 9},
	} {
		if got := reshaped(c.box, c.area, c.shape, 1); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}
