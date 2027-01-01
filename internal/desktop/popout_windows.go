package desktop

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"runtime"
	"slices"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// The windows of screens. By itself WebView2 would open them with a title bar and an address, which
// can't be taken off. So they get a window like our others. What they show has to come from the same
// environment as the page that opens them: that keeps both in one process, where they can share a
// stream.

// popout is the window of a screen.
type popout struct {
	window     *application.WebviewWindow
	shape      float64 // of the picture, as its width by its height
	controller *com    // nil until the page is there, and after the end
	view       *com
}

// Only the main thread uses these.
var (
	popouts []*popout
	onTop   bool // whether they stay on top of everything else
	opener  *com // the controller of the page that opens them
)

// The least size of one, at a scaling of 100 percent.
const leastWidth, leastHeight = 240, 135

// prepareWindows gets ready for the windows that the page opens.
func (d *Desktop) prepareWindows() {
	// Also when WebView2 had to be started again.
	d.window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			if err := d.allowPopouts(); err != nil {
				slog.Warn("screens open in windows of WebView2", "error", err)
			}
		})
	})
}

// allowPopouts opens windows of ours for the page, from now on.
func (d *Desktop) allowPopouts() error {
	// The page just came up, so these are left from one that crashed. Otherwise a page closes its own.
	for _, p := range popouts {
		p.window.Close()
	}
	environment, controller, err := pageIn(d.window)
	if err != nil || controller == opener {
		return err
	}
	opener.letGo()
	opener = controller
	opener.keep()
	view, err := ask[*com](controller, controllerView)
	if err != nil {
		return err
	}
	defer view.letGo()
	return view.on(viewOnNewWindow, func(asked *com) {
		if err := d.openPopout(environment, asked); err != nil {
			slog.Warn("open the window of a screen", "error", err)
		}
	})
}

// openPopout answers the page, which asks for a window. If that fails, WebView2 opens one of its own.
func (d *Desktop) openPopout(environment, asked *com) error {
	address, err := ask[*uint16](asked, newWindowAddress)
	if err != nil {
		return err
	}
	url := windows.UTF16PtrToString(address)
	windows.CoTaskMemFree(unsafe.Pointer(address))
	if url != "" && url != "about:blank" {
		return nil // only an empty one is for a screen, as the page fills it by itself
	}
	features, err := ask[*com](asked, newWindowFeatures)
	if err != nil {
		return err
	}
	defer features.letGo()
	width, noWidth := ask[uint32](features, featuresWidth)
	height, noHeight := ask[uint32](features, featuresHeight)
	screen, noScreen := d.window.GetScreen()
	if err := errors.Join(noWidth, noHeight, noScreen); err != nil {
		return err
	}
	var others []application.Rect
	for _, p := range popouts {
		others = append(others, p.window.Bounds())
	}
	box := roomFor(screen.WorkArea, int(width), int(height), onTop, others)

	// It takes a moment until there is a page in the window, and the one that asked waits for it.
	wait, err := ask[*com](asked, newWindowDeferral)
	if err != nil {
		return err
	}
	asked.keep()
	answer := func() {
		_ = wait.call(deferralComplete)
		wait.letGo()
		asked.letGo()
	}

	p := &popout{shape: float64(width) / float64(height)}
	look := d.look
	look.Title = "Sept"
	look.BackgroundColour = application.NewRGB(0, 0, 0)
	look.InitialPosition, look.X, look.Y = application.WindowXY, box.X, box.Y
	look.Width, look.Height = box.Width, box.Height
	look.AlwaysOnTop = onTop
	look.MaximiseButtonState = application.ButtonDisabled // it has full screen for that
	look.NativeContent = &application.NativeContentOptions{
		Attach: func(window *application.WebviewWindow) error {
			p.window = window
			popouts = append(popouts, p)
			wailsGets = w32.SetWindowLongPtr(p.handle(), w32.GWLP_WNDPROC, popoutGets)
			ready := handle(func(code uintptr, controller *com) {
				defer answer()
				if !slices.Contains(popouts, p) { // someone closed it already
					_ = asked.call(newWindowPutHandled, 1)
					if controller != nil {
						_ = controller.call(controllerClose)
					}
					return
				}
				err := failed(code)
				if err == nil {
					err = p.fill(controller)
				}
				if err == nil {
					err = errors.Join(
						asked.call(newWindowPutView, uintptr(unsafe.Pointer(p.view))),
						asked.call(newWindowPutHandled, 1),
					)
				}
				if err != nil {
					slog.Warn("show the window of a screen", "error", err)
					window.Close()
				}
			})
			defer ready.letGo()
			err := environment.call(environmentNewController, uintptr(window.NativeWindow()), uintptr(unsafe.Pointer(ready)))
			if err != nil {
				answer()
			}
			return err
		},
		Close: func(done func()) {
			application.InvokeAsync(func() {
				p.close()
				done()
			})
		},
	}
	go application.Get().Window.NewWithOptions(look) // not in here, where WebView2 waits for us
	return nil
}

// fill gives the window its page, and has it follow what that does.
func (p *popout) fill(controller *com) error {
	controller.keep()
	p.controller = controller
	var err error
	if p.view, err = ask[*com](controller, controllerView); err != nil {
		return err
	}
	settings, err := ask[*com](p.view, viewSettings)
	if err != nil {
		return err
	}
	defer settings.letGo()
	// Without what belongs to a browser, as in our other windows.
	later, err := settings.as(settings3)
	if err != nil {
		return err
	}
	defer later.letGo()
	for _, part := range []int{settingsPutStatusBar, settingsPutDevTools, settingsPutMenus, settingsPutZoom, settingsPutKeys} {
		if err := later.call(part, 0); err != nil {
			return err
		}
	}
	coloured, err := controller.as(controller2)
	if err != nil {
		return err
	}
	defer coloured.letGo()
	colour := uintptr(0xff) // how much of it covers what is behind, then red, green and blue
	if SquareCorners() && seeThrough(p.handle(), true) == nil {
		colour = 0
	}
	if err := coloured.call(controllerPutColour, colour); err != nil {
		return err
	}

	for event, do := range map[events.WindowEventType]func(){
		events.Windows.WindowDidResize: func() { p.fit(); p.settle() },
		events.Windows.WindowDidMove:   func() { _ = p.controller.call(controllerMoved) },
		events.Windows.WindowSetFocus:  p.focus,
	} {
		p.window.OnWindowEvent(event, func(*application.WindowEvent) {
			application.InvokeAsync(func() { p.ifThere(do) })
		})
	}
	err = errors.Join(
		p.view.on(viewOnTitle, func(*com) { p.ifThere(p.name) }),
		p.view.on(viewOnFullScreen, func(*com) { p.ifThere(p.fillScreen) }),
		p.view.on(viewOnCloseRequested, func(*com) { p.window.Close() }),
		controller.call(controllerPutVisible, 1),
	)
	p.fit()
	p.focus()
	p.measure()
	return err
}

// ifThere leaves out what comes after the end of the page.
func (p *popout) ifThere(do func()) {
	if p.controller != nil {
		do()
	}
}

// name gives the window the title of its page.
func (p *popout) name() {
	if title, err := ask[*uint16](p.view, viewTitle); err == nil {
		p.window.SetTitle(windows.UTF16PtrToString(title))
		windows.CoTaskMemFree(unsafe.Pointer(title))
	}
}

// fillScreen follows the page into full screen and back.
func (p *popout) fillScreen() {
	if on, err := ask[int32](p.view, viewFullScreen); err == nil && on != 0 {
		p.window.Fullscreen()
	} else {
		p.window.UnFullscreen()
	}
	arrange()
}

func (p *popout) close() {
	popouts = slices.DeleteFunc(popouts, func(other *popout) bool { return other == p })
	if p.controller == nil {
		return
	}
	_ = p.controller.call(controllerClose)
	p.view.letGo()
	p.controller.letGo()
	p.view, p.controller = nil, nil
}

func (p *popout) handle() w32.HWND { return w32.HWND(p.window.NativeWindow()) }

// fit makes the page as large as the window. Without a frame, Wails makes the inside of a window a
// pixel higher than the window.
func (p *popout) fit() {
	inside, whole := w32.GetClientRect(p.handle()), w32.GetWindowRect(p.handle())
	box := w32.RECT{Right: inside.Right, Bottom: min(inside.Bottom, whole.Bottom-whole.Top)}
	if runtime.GOARCH == "arm64" { // which passes something of this size as it is, and not where it is
		words := *(*[2]uintptr)(unsafe.Pointer(&box))
		_ = p.controller.call(controllerPutBounds, words[0], words[1])
		return
	}
	_ = p.controller.call(controllerPutBounds, uintptr(unsafe.Pointer(&box)))
}

func (d *Desktop) shapePopouts() {
	application.InvokeAsync(func() {
		for _, p := range popouts {
			p.ifThere(p.measure)
		}
	})
}

// measure asks the page for the size of its picture. One that is sent smaller can be a little off.
func (p *popout) measure() {
	answer := handle(func(_ uintptr, answer *com) {
		var size [2]float64
		if answer != nil {
			_ = json.Unmarshal([]byte(windows.UTF16PtrToString((*uint16)(unsafe.Pointer(answer)))), &size)
		}
		shape := size[0] / size[1]
		if size[0] > 0 && size[1] > 0 && math.Abs(shape/p.shape-1) > 0.01 {
			p.shape = shape
			p.ifThere(p.settle)
		}
	})
	defer answer.letGo()
	ask := windows.StringToUTF16Ptr(`(v => v ? [v.videoWidth, v.videoHeight] : [0, 0])(document.querySelector("video"))`)
	_ = p.view.call(viewRun, uintptr(unsafe.Pointer(ask)), uintptr(unsafe.Pointer(answer)))
}

// settle gives the window the shape of its picture, after that changed or something other than
// someone at its edge resized it.
func (p *popout) settle() {
	box, screen := w32.GetWindowRect(p.handle()), w32.GetMonitorInfoForWindow(p.handle())
	if !w32.IsWindowNormal(p.handle()) {
		return
	}
	if width, height := float64(box.Right-box.Left), float64(box.Bottom-box.Top); math.Abs(width/p.shape-height) < 3 {
		return // as near as whole pixels get
	}
	to := reshaped(*box, screen.RcWork, p.shape, p.scale())
	w32.SetWindowPos(p.handle(), 0, int(to.Left), int(to.Top), int(to.Right-to.Left), int(to.Bottom-to.Top),
		w32.SWP_NOZORDER|w32.SWP_NOACTIVATE)
}

func (p *popout) scale() float64 { return float64(w32.GetDpiForWindow(p.handle())) / 96 }

// popoutGets is what Windows tells these windows. All but one thing is for Wails.
var (
	wailsGets  uintptr
	popoutGets = windows.NewCallback(func(window w32.HWND, message uint32, edge, box uintptr) uintptr {
		for _, p := range popouts {
			if message == w32.WM_SIZING && p.handle() == window {
				to := *(**w32.RECT)(unsafe.Pointer(&box)) // where it is about to be
				*to = resized(*to, w32.GetMonitorInfoForWindow(window).RcWork, edge, p.shape, p.scale())
				return 1
			}
		}
		return w32.CallWindowProc(wailsGets, window, message, edge, box)
	})
)

// resized gives a window the shape of its picture while someone drags one of its edges or corners.
// What is across from that stays where it is. Windows numbers them from 1 to 8: the left and the right
// edge, then the upper one with its two corners, and the lower one with its own.
func resized(box, area w32.RECT, edge uintptr, shape, scale float64) w32.RECT {
	width, height := float64(box.Right-box.Left), float64(box.Bottom-box.Top)
	left, top := edge%3 == 1, edge/3 == 1
	switch {
	case edge%3 == 0: // only up or down
		width = height * shape
	case edge > 2: // a corner goes with the pointer where that is further out
		width = max(width, height*shape)
	}
	w, h := sized(width, area, shape, scale)
	if left {
		box.Left = box.Right - w
	}
	if top {
		box.Top = box.Bottom - h
	}
	box.Right, box.Bottom = box.Left+w, box.Top+h
	return box
}

// reshaped gives a window another shape. Its middle and its longer side stay, if there is room.
func reshaped(box, area w32.RECT, shape, scale float64) w32.RECT {
	side := float64(max(box.Right-box.Left, box.Bottom-box.Top))
	w, h := sized(min(side, side*shape), area, shape, scale)
	x := max(area.Left, min((box.Left+box.Right-w)/2, area.Right-w))
	y := max(area.Top, min((box.Top+box.Bottom-h)/2, area.Bottom-h))
	return w32.RECT{Left: x, Top: y, Right: x + w, Bottom: y + h}
}

// sized gives a window of this width the height for its picture. It's never too small, and never larger
// than the screen: Windows would cut that off, and the shape would be gone.
func sized(width float64, area w32.RECT, shape, scale float64) (w, h int32) {
	width = min(width, float64(area.Right-area.Left), float64(area.Bottom-area.Top)*shape)
	width = max(width, leastWidth*scale, leastHeight*scale*shape)
	return int32(math.Round(width)), int32(math.Round(width / shape))
}

// focus gives the page the keyboard, if the window has it.
func (p *popout) focus() {
	if w32.GetForegroundWindow() == p.handle() {
		_ = p.controller.call(controllerMoveFocus, 0)
	}
}

func (d *Desktop) keepOnTop(on bool) {
	application.InvokeAsync(func() {
		onTop = on
		arrange()
	})
}

// arrange puts the windows on top of everything else, or back among the others. None takes the
// keyboard by that.
func arrange() {
	to := w32.HWND_NOTOPMOST
	if onTop {
		to = w32.HWND_TOPMOST
	}
	for _, p := range popouts {
		raise(p.handle(), to)
	}
	for _, p := range popouts {
		if p.window.IsFullscreen() { // or those that were on top would be in front of it
			raise(p.handle(), w32.HWND_TOP)
		}
	}
}

func raise(window, to w32.HWND) {
	w32.SetWindowPos(window, to, 0, 0, 0, 0, w32.SWP_NOMOVE|w32.SWP_NOSIZE|w32.SWP_NOACTIVATE)
}

func (d *Desktop) movePopout(edge string) {
	application.InvokeAsync(func() {
		pressed := (w32.GetAsyncKeyState(w32.VK_LBUTTON)|w32.GetAsyncKeyState(w32.VK_RBUTTON))&0x8000 != 0
		for _, p := range popouts {
			if !pressed || p.handle() != w32.GetForegroundWindow() {
				continue // the page is late, or it's another one
			}
			// What the pages of other windows say for this. Windows then moves it until the button is up.
			if edge == "" {
				p.window.HandleMessage("wails:drag")
			} else {
				p.window.HandleMessage("wails:resize:" + edge + "-resize")
			}
		}
	})
}

// roomFor finds the place of a new window: on top of other apps in the bottom right corner, above
// those in the way, and otherwise in the middle, each a little further down than the one before.
func roomFor(area application.Rect, width, height int, onTop bool, others []application.Rect) application.Rect {
	const gap = 16
	x, y := area.X+(area.Width-width)/2, area.Y+(area.Height-height)/2
	if onTop {
		x, y = area.X+area.Width-width-gap, area.Y+area.Height-height-gap
	}
	taken := func(other application.Rect) bool {
		if onTop {
			return x < other.X+other.Width && other.X < x+width && y < other.Y+other.Height && other.Y < y+height
		}
		return max(x-other.X, other.X-x, y-other.Y, other.Y-y) < gap
	}
	for {
		i := slices.IndexFunc(others, taken)
		if i < 0 {
			return within(area, x, y, width, height)
		}
		if onTop {
			y = others[i].Y - height - gap
		} else {
			x, y = x+2*gap, y+2*gap
		}
	}
}
