// Sept is a chat and calling app for small groups, without a central service.
package main

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/piheta/sept/internal/app"
	"github.com/piheta/sept/internal/desktop"
	"github.com/piheta/sept/internal/update"
)

// alone is how long the window has to be closed before Sept restarts by itself for an update.
const alone = 10 * time.Minute

// version is set by release builds, see build/Taskfile.yml. Others don't update.
var version string

//go:embed all:frontend/dist
var assets embed.FS

var extension = regexp.MustCompile(`^\.[A-Za-z0-9]+$`)

func init() {
	application.RegisterEvent[app.State](app.EventState)
	application.RegisterEvent[app.MessagesEvent](app.EventMessages)
	application.RegisterEvent[app.NotifyEvent](app.EventNotify)
	application.RegisterEvent[app.TypingEvent](app.EventTyping)
	application.RegisterEvent[app.CallEvent](app.EventCall)
	application.RegisterEvent[app.FileEvent](app.EventFile)
	application.RegisterEvent[app.LinkEvent](app.EventLink)
	application.RegisterEvent[update.Status](update.Event)
	application.RegisterEvent[application.Void](update.EventIdle)
	application.RegisterEvent[desktop.Place](desktop.EventOpen)
	application.RegisterEvent[application.Void](desktop.EventClosed)
	application.RegisterEvent[[]desktop.Chat](desktop.EventWindows)
	application.RegisterEvent[desktop.Place](desktop.EventLeaving)
	application.RegisterEvent[string](desktop.EventKeys)
}

func main() {
	// How an update finds out that a version runs, before it takes the place of this one.
	if len(os.Args) == 2 && os.Args[1] == "-try" {
		update.Try(version)
		return
	}
	dir, err := dataDir()
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) > 2 && os.Args[1] == "-watch" {
		update.Watch(dir, os.Args[2], os.Args[3:])
		return
	}

	var core *app.App
	var desk *desktop.Desktop
	var window *application.WebviewWindow
	ready := make(chan struct{}) // closes when the window is there
	emit := func(event string, data any) { application.Get().Event.Emit(event, data) }
	updates := update.New(version, dir, emit)
	policy := application.ActivationPolicyRegular
	if desktop.InBackground() {
		policy = application.ActivationPolicyAccessory // the only one that doesn't take the focus
	}
	pages := http.NewServeMux()
	lock := sha256.Sum256([]byte(dir))
	id := hex.EncodeToString(lock[:8])
	if runtime.GOOS == "linux" && id[0] <= '9' {
		id = "n" + id // D-Bus refuses a digit there. Any other id stays, so that an older Sept is found.
	}
	ui := application.New(application.Options{
		Name:        "Sept",
		Description: "Chat and calls without a central service",
		Assets:      application.AssetOptions{Handler: pages},
		Mac:         application.MacOptions{ActivationPolicy: policy},
		// A second start only shows the window of the first.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.github.piheta.sept." + id,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				go func() {
					<-ready
					desk.Show()
				}()
			},
		},
		OnShutdown: func() {
			updates.Close()
			if err := core.Close(); err != nil {
				log.Print(err)
			}
		},
		PostShutdown: updates.Finish,
	})
	// Wails lets the next Sept start as soon as this one begins to quit. Two of them would
	// spoil the data.
	if err := updates.Alone(); err != nil {
		log.Fatal(err)
	}
	updates.Begin()
	giveUp := func(err error) {
		log.Print(err)
		updates.Rescue() // a newer version may be able to open the data
		os.Exit(1)
	}
	if core, err = app.New(dir, emit); err != nil {
		giveUp(err)
	}
	desk = desktop.New(core, emit)
	updates.Idle = func() bool { return desk.Closed() > alone && !core.Busy() }
	updates.Quit = ui.Quit
	updates.Works = core.Settle
	updates.Reopen = func() (args []string) {
		if desk.Closed() > 0 {
			args = append(args, update.Background)
		}
		return args
	}
	ui.RegisterService(application.NewService(core))
	ui.RegisterService(application.NewService(updates))
	ui.RegisterService(application.NewService(desk))
	pages.Handle("/", application.AssetFileServerFS(assets))
	pages.Handle("/files/", core)
	pages.Handle("/pictures/", core)

	core.TooOld = updates.Refused
	core.StartOver = updates.Again
	core.AskWhere = func(name string) (string, error) {
		ask := application.Get().Dialog.SaveFile().SetFilename(name).CanCreateDirectories(true).AttachToWindow(window)
		if from := ui.Window.Current(); from != nil { // a chat can have one of its own
			ask.AttachToWindow(from)
		}
		if ext := filepath.Ext(name); runtime.GOOS == "windows" && extension.MatchString(ext) {
			// Windows may hide the extension, and only puts it back if it knows the type.
			ask.AddFilter(strings.ToUpper(ext[1:])+" file", "*"+ext).AddFilter("All files", "*.*")
		}
		path, err := ask.PromptForSingleSelection()
		if err != nil && err.Error() == "cancelled by user" { // only Windows sees that as an error
			return "", nil
		}
		return path, err
	}

	background, colour := application.BackgroundTypeTranslucent, application.NewRGBA(0, 0, 0, 0)
	if runtime.GOOS != "darwin" {
		// Linux doesn't blur what is behind the window, and on Windows too much of it shows.
		// This is the colour of the page, and looks like a Mac's window on a dark desktop.
		background, colour = application.BackgroundTypeSolid, application.NewRGB(25, 31, 40)
	}
	border := uint32(0x281F19) // the same, as blue, green, red
	frame := &application.WindowTheme{BorderColour: &border}
	fixWindowDrag()
	adjustWebView()
	look := application.WebviewWindowOptions{
		// The page draws the title bar there, see TitleBar.svelte.
		Frameless:        runtime.GOOS == "windows",
		BackgroundType:   background,
		BackgroundColour: colour,
		Mac: application.MacWindow{
			Backdrop:   application.MacBackdropTranslucent,
			TitleBar:   application.MacTitleBarHiddenInset,
			Appearance: application.NSAppearanceNameDarkAqua,
			// Moves the window at once, also when another app is active. The page only
			// hears of a press when ours is. No higher, or the buttons stop working.
			InvisibleTitleBarHeight: 18,
			WebviewPreferences: application.MacWebviewPreferences{
				FullscreenEnabled: application.Enabled,
				// Without this, people who join without a microphone hear nothing.
				EnableAutoplayWithoutUserAction: application.Enabled,
			},
		},
		Windows: application.WindowsWindow{
			Theme:       application.Dark,
			CustomTheme: application.ThemeSettings{DarkModeActive: frame, DarkModeInactive: frame},
			// The page rounds the corners there, and the shadow would stay square.
			DisableFramelessWindowDecorations: desktop.SquareCorners(),
		},
	}
	first := look
	first.Title, first.URL, first.Hidden = "Sept", "/", desk.Hidden()
	first.Width, first.Height = 1000, 640
	first.MinWidth, first.MinHeight = 400, 250
	// The operating system still asks once. This only skips the webview's
	// own prompt, which would otherwise come up for every call.
	first.Permissions = map[application.PermissionType]application.Permission{
		application.PermissionMicrophone: application.PermissionAllow,
		application.PermissionCamera:     application.PermissionAllow,
	}
	window = ui.Window.NewWithOptions(first)

	desk.Attach(window, look)
	there := sync.OnceFunc(func() { close(ready) })
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { there() })

	if err := core.Start(); err != nil {
		giveUp(err)
	}
	updates.Start()
	if err := ui.Run(); err != nil {
		log.Fatal(err)
	}
}

// dataDir is where the identity and history live. SEPT_DATA overrides it, which
// also makes it possible to run several people on one machine.
func dataDir() (string, error) {
	dir := os.Getenv("SEPT_DATA")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "Sept")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return dir, os.MkdirAll(dir, 0o700)
}
