// Package desktop is Sept outside its window: notifications, the number of unread
// messages on its icon, and the icon in the menu bar or tray that keeps it within reach
// while the window is closed. The page decides what is worth telling, as it knows what is
// muted and what someone is looking at.
package desktop

import (
	"context"
	_ "embed"
	"errors"
	"html"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/piheta/sept/internal/update"
)

// Events to the page.
const (
	EventOpen   = "open"   // someone clicked a notification about this Place
	EventClosed = "closed" // the window closed, and Sept keeps running
)

//go:embed icons/menubar.png
var menuBarIcon []byte

//go:embed icons/tray.png
var trayIcon []byte

//go:embed icons/tray-unread.png
var unreadIcon []byte

// Place is a channel, the one channel of a private chat, or without a Channel a server's page.
type Place struct {
	Server  string `json:"server"`
	Channel string `json:"channel"`
}

// Status is what the settings show.
type Status struct {
	// Notifies is false while the system doesn't let us.
	Notifies bool `json:"notifies"`
	// Tray is false on a desktop without a place for our icon. Sept can't keep running
	// there, as nobody could tell or end it.
	Tray    bool `json:"tray"`
	Keeps   bool `json:"keeps"`   // running when the window closes
	AtLogin bool `json:"atLogin"` // starts then
}

// Settings remembers whether Sept keeps running when its window closes.
type Settings interface {
	KeepsRunning() bool
	SetKeepsRunning(on bool) error
}

type Desktop struct {
	settings Settings
	emit     func(event string, data any)
	window   *application.WebviewWindow
	look     application.WebviewWindowOptions   // what all windows have in common
	hidden   bool                               // starts without showing the window
	notes    *notifications.NotificationService // nil where the system has none for us

	opening sync.Mutex // held while a chat gets its window

	mu     sync.Mutex
	chats  []*chatWindow
	tray   *application.SystemTray // while Sept keeps running when the window closes
	closed time.Time               // since when the main window is, or zero
	bare   bool                    // a Mac's window goes without its buttons
	unread int
}

func New(settings Settings, emit func(event string, data any)) *Desktop {
	return &Desktop{settings: settings, emit: emit}
}

// ServiceStartup connects to the system's notifications. Wails would give up on the whole
// app without them, and they are missing from a program that isn't in an app on a Mac.
func (d *Desktop) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	notes := notifications.New()
	if err := notes.ServiceStartup(ctx, options); err != nil {
		slog.Info("no notifications", "error", err)
	} else {
		d.notes = notes
		notes.OnNotificationResponse(d.clicked)
		nameHidden()
	}
	startBadge(ctx, options)
	return nil
}

func (d *Desktop) ServiceShutdown() error {
	if d.notes == nil {
		return nil
	}
	return d.notes.ServiceShutdown()
}

// InBackground tells whether Sept was opened to go on without its window.
func InBackground() bool { return slices.Contains(os.Args[1:], update.Background) }

// Hidden tells whether to start without showing the window, as at login.
//
//wails:ignore
func (d *Desktop) Hidden() bool {
	if d.hidden = d.keeps() && (InBackground() || startsHidden()); d.hidden {
		d.closed = time.Now()
	}
	return d.hidden
}

// Attach takes over what closing the window does. It must run before the app does. `look` is what
// other windows of Sept have in common with it.
//
//wails:ignore
func (d *Desktop) Attach(window *application.WebviewWindow, look application.WebviewWindowOptions) {
	d.window, d.look = window, look
	d.prepareWindows()
	d.reopen()
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		if !d.keeps() {
			application.Get().Quit()
			return
		}
		d.addTray() // if the desktop had no place for it when we started
		d.setClosed(time.Now())
		d.hide()
		d.emit(EventClosed, nil)
	})
	window.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		if window.IsVisible() { // Linux says so of a hidden one that has loaded, too
			d.setClosed(time.Time{})
		}
		// Windows makes a new button in the taskbar, which takes a moment.
		time.AfterFunc(time.Second, d.mark)
	})
	window.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) {
		if d.notes != nil { // whoever is here sees what is unread. Windows can't take them back.
			_ = d.notes.RemoveAllDeliveredNotifications()
		}
	})
	if runtime.GOOS == "darwin" {
		for _, change := range []events.WindowEventType{events.Mac.WindowWillEnterFullScreen, events.Mac.WindowDidExitFullScreen} {
			window.OnWindowEvent(change, func(*application.WindowEvent) {
				d.placeButtons(change == events.Mac.WindowWillEnterFullScreen)
			})
		}
	}
	if d.keeps() {
		d.addTray()
	}
	if InBackground() {
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			showIcon()
			d.mark()
		})
	} else if d.hidden {
		whenOpened(d.Show)
	}
}

func (d *Desktop) setClosed(since time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = since
}

func (d *Desktop) isClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.closed.IsZero()
}

// Closed returns for how long the window has been, or 0 while it's open, or that of a chat is.
//
//wails:ignore
func (d *Desktop) Closed() time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed.IsZero() || len(d.chats) > 0 {
		return 0
	}
	return time.Since(d.closed)
}

// ShowButtons shows or hides the three in the top left of a Mac's window. They are on the sidebar,
// and would be on top of a chat without it. The keys for them work anyway.
func (d *Desktop) ShowButtons(on bool) {
	if runtime.GOOS != "darwin" || d.window == nil {
		return
	}
	d.mu.Lock()
	d.bare = !on
	d.mu.Unlock()
	d.placeButtons(d.window.IsFullscreen())
}

// placeButtons leaves them alone in full screen, where macOS only shows them with its menu bar.
func (d *Desktop) placeButtons(fullscreen bool) {
	d.mu.Lock()
	state := application.ButtonEnabled
	if d.bare && !fullscreen {
		state = application.ButtonHidden
	}
	d.mu.Unlock()
	d.window.SetCloseButtonState(state)
	d.window.SetMinimiseButtonState(state)
	d.window.SetMaximiseButtonState(state)
}

// KeepOnTop keeps the windows of screens on top of everything else, or no longer. The page opens those
// itself.
func (d *Desktop) KeepOnTop(on bool) { d.keepOnTop(on) }

// MovePopout is for a press in the window of a screen on Windows, which has nothing around the picture
// to take hold of: it moves the window, or resizes it at an edge such as "se".
func (d *Desktop) MovePopout(edge string) { d.movePopout(edge) }

// ShapePopouts is for a picture that has another shape than before, in the window of a screen on
// Windows. The window takes that on, and keeps it while someone resizes it.
func (d *Desktop) ShapePopouts() { d.shapePopouts() }

// RoundCorners is how a page asks whether to round the corners of its window, as some systems leave them
// square. If so, what is behind the window shows from then on where the page has nothing. Until then the
// window has a colour, and is there without its page.
func (d *Desktop) RoundCorners(ctx context.Context) bool {
	window, ok := ctx.Value(application.WindowKey).(*application.WebviewWindow)
	return ok && roundCorners(window, d.look.BackgroundColour)
}

// Show brings the window to the front, also when it is closed.
//
//wails:ignore
func (d *Desktop) Show() {
	d.setClosed(time.Time{})
	d.window.UnMinimise()
	d.window.Show()
	d.window.Focus()
}

func (d *Desktop) hide() {
	if runtime.GOOS != "darwin" || !d.window.IsFullscreen() {
		d.window.Hide()
		return
	}
	// A Mac would keep showing the empty screen that the window had to itself.
	var off func()
	off = d.window.OnWindowEvent(events.Mac.WindowDidExitFullScreen, func(*application.WindowEvent) {
		off()
		d.window.Hide()
	})
	d.window.UnFullscreen()
}

func (d *Desktop) keeps() bool { return d.settings.KeepsRunning() && hasTray() }

func (d *Desktop) addTray() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tray != nil {
		return
	}
	menu := application.NewMenu()
	menu.Add("Open Sept").OnClick(func(*application.Context) { d.Show() })
	menu.AddSeparator()
	menu.Add("Quit Sept").OnClick(func(*application.Context) { application.Get().Quit() })
	d.tray = application.Get().SystemTray.New()
	d.tray.SetMenu(menu)
	if runtime.GOOS == "darwin" { // where a click opens the menu, and a label is shown
		d.tray.SetTemplateIcon(menuBarIcon)
		return
	}
	d.tray.SetLabel("Sept")
	d.tray.OnClick(d.Show)
	d.markTray()
}

func (d *Desktop) Status() (Status, error) {
	s := Status{Tray: hasTray(), Keeps: d.settings.KeepsRunning()}
	var err error
	if d.notes != nil {
		if s.Notifies, err = d.notes.CheckNotificationAuthorization(); err != nil {
			return s, err
		}
	}
	s.AtLogin, err = application.Get().Autostart.IsEnabled()
	if errors.Is(err, application.ErrAutostartNotSupported) {
		err = nil
	}
	return s, err
}

// Allow asks to be let to notify, which a Mac does once. It returns the answer.
func (d *Desktop) Allow() (bool, error) {
	if d.notes == nil {
		return false, nil
	}
	ok, err := d.notes.RequestNotificationAuthorization()
	if err != nil {
		slog.Warn("ask for notifications", "error", err)
	}
	return ok, err
}

func noteID(place Place) string { return place.Server + "/" + place.Channel }

// Notify shows a notification, in place of an earlier one about the same Place where the
// system can do that. It makes no sound: the page plays Sept's own.
func (d *Desktop) Notify(place Place, title, text string) error {
	if d.notes == nil {
		return errors.New("there are no notifications here")
	}
	if runtime.GOOS == "linux" {
		text = html.EscapeString(text) // or others could write links and pictures into it
	}
	options := notifications.NotificationOptions{
		ID: noteID(place), Title: title, Body: text,
		Data:  map[string]any{"server": place.Server, "channel": place.Channel},
		Sound: &notifications.NotificationSound{Silent: true},
	}
	if runtime.GOOS == "darwin" {
		options.CategoryID = "message"                      // see nameHidden
		return d.notes.SendNotificationWithActions(options) // the one that looks at the category
	}
	return d.notes.SendNotification(options)
}

func (d *Desktop) clicked(r notifications.NotificationResult) {
	if r.Error != nil {
		slog.Warn("notification", "error", r.Error)
	}
	if r.Error != nil || r.Response.ActionIdentifier != notifications.DefaultActionIdentifier {
		return
	}
	server, _ := r.Response.UserInfo["server"].(string)
	channel, _ := r.Response.UserInfo["channel"].(string)
	place := Place{server, channel}
	switch {
	case server == "":
		d.Show()
	case d.chat(place) != nil: // where they chose to have it
		front(d.chat(place))
	default:
		d.OpenInMain(place)
	}
}

// SetUnread puts the number of unread messages on Sept's icon, and nothing for none.
func (d *Desktop) SetUnread(count int) {
	d.mu.Lock()
	d.unread = count
	d.mu.Unlock()
	d.mark()
}

func (d *Desktop) mark() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := setBadge(d.unread); err != nil {
		slog.Info("show the number of unread messages", "error", err)
	}
	if d.tray != nil && runtime.GOOS != "darwin" {
		d.markTray()
	}
}

// markTray expects d.mu. A closed window has nothing in the taskbar to put the number on.
// A Mac's Dock does.
func (d *Desktop) markTray() {
	if d.unread > 0 {
		d.tray.SetIcon(unreadIcon)
	} else {
		d.tray.SetIcon(trayIcon)
	}
}

// KeepRunning chooses whether Sept goes on when its window closes.
func (d *Desktop) KeepRunning(on bool) error {
	if err := d.settings.SetKeepsRunning(on); err != nil {
		return err
	}
	if d.keeps() {
		d.addTray()
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tray != nil {
		d.tray.Destroy()
		d.tray = nil
	}
	return nil
}

// StartAtLogin makes the system start Sept when this person logs in, or stops that.
func (d *Desktop) StartAtLogin(on bool) error {
	login := application.Get().Autostart
	if !on {
		return login.Disable()
	}
	if err := login.EnableWithOptions(application.AutostartOptions{Arguments: []string{update.Background}}); err != nil {
		return err
	}
	if set, err := login.IsEnabled(); err != nil || set {
		return err
	}
	return errors.New("allow Sept in System Settings, under General and Login Items")
}
