package desktop

import (
	"net/url"
	"runtime"
	"slices"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Chats in windows of their own. Such a window has the page once more, with the chat in its
// address. What belongs to the whole app stays with the page of the main window, which can
// show the same chat.

// Events to the pages. All of them get each one.
const (
	EventWindows = "windows" // which chats have a window, and whether someone looks at it
	EventLeaving = "leaving" // someone closes the window of this Place, and something in it would be lost
	EventKeys    = "keys"    // a shortcut for the main window, pressed in another one
)

// Point is a place in the main window.
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Chat is a chat that has a window.
type Chat struct {
	Place
	Front bool `json:"front"` // someone looks at it there
}

type chatWindow struct {
	place  Place
	window *application.WebviewWindow
	holds  bool // closing it would lose something
	front  bool
}

// The size of a new one.
const chatWidth, chatHeight = 480, 600

// Where in it the pointer is after a drop: on its header.
const holdX, holdY = chatWidth / 4, 32

// OpenChat opens a chat in a window of its own, or brings the one that it has to the front. It
// comes up where the pointer is in the main window, or without that, beside it.
func (d *Desktop) OpenChat(place Place, title string, at *Point) {
	d.opening.Lock() // or two clicks open two
	defer d.opening.Unlock()
	known := d.chat(place)
	if known != nil && at == nil {
		front(known)
		return
	}
	x, y := d.window.Position()
	if at != nil {
		x, y = x+at.X-holdX, y+at.Y-holdY
	} else {
		n := len(d.Chats()) + 1
		x, y = x+48*n, y+48*n
	}
	screen := application.Get().Screen.ScreenNearestDipPoint(application.Point{X: x + holdX, Y: y + holdY})
	if known != nil {
		if screen != nil {
			w, h := known.Size()
			box := within(screen.WorkArea, x, y, w, h)
			known.SetPosition(box.X, box.Y)
		}
		front(known)
		return
	}

	look := d.look
	look.Title = title
	look.URL = "/?" + url.Values{"server": {place.Server}, "channel": {place.Channel}}.Encode()
	look.Width, look.Height = chatWidth, chatHeight
	look.MinWidth, look.MinHeight = 300, 250
	// A Mac's window has no title bar and no buttons: the header of the chat moves it, and closes
	// it. On Windows it has no frame, like the main one, and the page draws no title bar in it.
	if runtime.GOOS == "darwin" {
		look.Mac.TitleBar = application.MacTitleBarHidden
		look.Mac.InvisibleTitleBarHeight = 0
		look.MinimiseButtonState, look.MaximiseButtonState = application.ButtonHidden, application.ButtonHidden
		look.CloseButtonState = application.ButtonHidden
	}
	if screen != nil {
		box := within(screen.WorkArea, x, y, look.Width, look.Height)
		look.InitialPosition, look.X, look.Y, look.Height = application.WindowXY, box.X, box.Y, box.Height
		// Wails goes by the main window's screen on Linux, if we don't name one. On a Mac, naming one
		// puts the window in the wrong place. Wayland decides by itself where it goes.
		if runtime.GOOS == "linux" {
			look.Screen = screen
			look.X, look.Y = box.X-screen.WorkArea.X, box.Y-screen.WorkArea.Y
		}
	}
	window := application.Get().Window.NewWithOptions(look)
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if d.holds(place) {
			e.Cancel()
			front(window)
			d.emit(EventLeaving, place)
			return
		}
		d.forget(place)
	})
	window.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) {
		if d.notes != nil {
			_ = d.notes.RemoveDeliveredNotification(noteID(place))
		}
	})
	d.mu.Lock()
	d.chats = append(d.chats, &chatWindow{place: place, window: window})
	d.mu.Unlock()
	d.emit(EventWindows, d.Chats())
}

// within moves a window so that all of it is on a screen, and makes it lower if it has to.
func within(area application.Rect, x, y, width, height int) application.Rect {
	height = min(height, area.Height)
	return application.Rect{
		X:      max(area.X, min(x, area.X+area.Width-width)),
		Y:      max(area.Y, min(y, area.Y+area.Height-height)),
		Width:  width,
		Height: height,
	}
}

// Chats returns those that have a window.
func (d *Desktop) Chats() []Chat {
	d.mu.Lock()
	defer d.mu.Unlock()
	chats := make([]Chat, len(d.chats))
	for i, chat := range d.chats {
		chats[i] = Chat{chat.place, chat.front}
	}
	return chats
}

// chat returns the window of a chat, or nil if it has none.
func (d *Desktop) chat(place Place) *application.WebviewWindow {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, chat := range d.chats {
		if chat.place == place {
			return chat.window
		}
	}
	return nil
}

func front(window *application.WebviewWindow) {
	window.UnMinimise()
	window.Show()
	window.Focus()
}

// ChatInFront is how the page in such a window says whether someone looks at it. The main
// window's page is the one to tell about new messages, and leaves out what is read here.
func (d *Desktop) ChatInFront(place Place, on bool) {
	d.mu.Lock()
	changed := false
	for _, chat := range d.chats {
		if chat.place == place && chat.front != on {
			chat.front, changed = on, true
		}
	}
	d.mu.Unlock()
	if changed {
		d.emit(EventWindows, d.Chats())
	}
}

// CloseChat closes the window of a chat, as someone would.
func (d *Desktop) CloseChat(place Place) {
	if window := d.chat(place); window != nil {
		window.Close()
	}
}

// HoldChat is how the page in such a window says whether closing it would lose something. Then
// the page is told instead, and asks.
func (d *Desktop) HoldChat(place Place, on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, chat := range d.chats {
		if chat.place == place {
			chat.holds = on
		}
	}
}

func (d *Desktop) holds(place Place) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.ContainsFunc(d.chats, func(c *chatWindow) bool { return c.place == place && c.holds })
}

func (d *Desktop) forget(place Place) {
	d.mu.Lock()
	d.chats = slices.DeleteFunc(d.chats, func(c *chatWindow) bool { return c.place == place })
	if !d.closed.IsZero() {
		d.closed = time.Now() // someone was here until now
	}
	d.mu.Unlock()
	d.emit(EventWindows, d.Chats())
}

// OpenInMain shows a place in the main window, for a page in another one.
func (d *Desktop) OpenInMain(place Place) {
	d.Show()
	d.emit(EventOpen, place)
}

// PressInMain runs a shortcut in the main window, and brings that to the front if asked.
func (d *Desktop) PressInMain(keys string, show bool) {
	if show {
		d.Show()
	}
	d.emit(EventKeys, keys)
}

// reopen brings the main window back with a click in a Mac's Dock. macOS only does that when no
// window is open, and that of a chat may be.
func (d *Desktop) reopen() {
	if runtime.GOOS != "darwin" {
		return
	}
	application.Get().Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		if d.isClosed() {
			d.Show()
		}
	})
}
