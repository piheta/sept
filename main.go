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

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/piheta/sept/internal/app"
	"github.com/piheta/sept/internal/desktop"
	"github.com/piheta/sept/internal/update"
)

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
	application.RegisterEvent[update.Status](update.Event)
	application.RegisterEvent[desktop.Place](desktop.EventOpen)
	application.RegisterEvent[application.Void](desktop.EventClosed)
}

func main() {
	// An update runs this program once more, to replace it. That has to happen
	// before anything else, as the data is still in use.
	updater.HandleHelperMode()
	dir, err := dataDir()
	if err != nil {
		log.Fatal(err)
	}
	emit := func(event string, data any) { application.Get().Event.Emit(event, data) }
	core, err := app.New(dir, emit)
	if err != nil {
		log.Fatal(err)
	}

	updates := update.New(version, func(s update.Status) { emit(update.Event, s) })
	desk := desktop.New(core, emit)

	pages := http.NewServeMux()
	pages.Handle("/", application.AssetFileServerFS(assets))
	pages.Handle("/files/", core)
	pages.Handle("/pictures/", core)

	var window *application.WebviewWindow
	core.AskWhere = func(name string) (string, error) {
		ask := application.Get().Dialog.SaveFile().SetFilename(name).CanCreateDirectories(true).AttachToWindow(window)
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
	lock := sha256.Sum256([]byte(dir))
	id := hex.EncodeToString(lock[:8])
	if runtime.GOOS == "linux" && id[0] <= '9' {
		id = "n" + id // D-Bus refuses a digit there. Any other id stays, so that an older Sept is found.
	}
	ui := application.New(application.Options{
		Name:        "Sept",
		Description: "Chat and calls without a central service",
		Services: []application.Service{
			application.NewService(core), application.NewService(updates), application.NewService(desk),
		},
		Assets: application.AssetOptions{Handler: pages},
		// Two processes writing to the same log would corrupt it.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.github.piheta.sept." + id,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if window != nil {
					desk.Show()
				}
			},
		},
		OnShutdown: func() {
			updates.Close()
			if err := core.Close(); err != nil {
				log.Print(err)
			}
		},
	})

	background, colour := application.BackgroundTypeTranslucent, application.NewRGBA(0, 0, 0, 0)
	if runtime.GOOS == "linux" {
		// Nothing blurs what is behind the window there, and the grey of GTK is too
		// light to read on. This looks like the others do on a dark desktop.
		background, colour = application.BackgroundTypeSolid, application.NewRGB(35, 40, 43)
	}
	// Windows has its own title bar. It gets the colour that the page has below it.
	bar, text := uint32(0x281F19), uint32(0xEBE7E5) // blue, green, red
	titleBar := &application.WindowTheme{TitleBarColour: &bar, BorderColour: &bar, TitleTextColour: &text}
	fixWindowDrag()
	adjustWebView()
	window = ui.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Sept",
		Width:            1000,
		Height:           640,
		MinWidth:         400,
		MinHeight:        250,
		URL:              "/",
		Hidden:           desk.Hidden(),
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
			BackdropType: application.Acrylic,
			Theme:        application.Dark,
			CustomTheme:  application.ThemeSettings{DarkModeActive: titleBar, DarkModeInactive: titleBar},
		},
		// The operating system still asks once. This only skips the webview's
		// own prompt, which would otherwise come up for every call.
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionMicrophone: application.PermissionAllow,
			application.PermissionCamera:     application.PermissionAllow,
		},
	})

	desk.Attach(window)

	if err := core.Start(); err != nil {
		log.Fatal(err)
	}
	if err := updates.Start(ui.Updater); err != nil {
		log.Print(err) // everything else works without
	}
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
