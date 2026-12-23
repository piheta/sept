//go:build !server

package desktop

import (
	"context"

	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func startBadge(context.Context, application.ServiceOptions) {}

// setBadge tells the docks that show numbers, such as those of Ubuntu and KDE. The others
// ignore it. They find our icon by the name of the file that build/linux/nfpm installs.
func setBadge(count int) error {
	bus, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	return bus.Emit("/com/github/piheta/sept", "com.canonical.Unity.LauncherEntry.Update",
		"application://sept.desktop", map[string]dbus.Variant{
			"count":         dbus.MakeVariant(int64(count)),
			"count-visible": dbus.MakeVariant(count > 0),
		})
}

// hasTray looks for what shows icons of apps. GNOME only does with an extension, which
// Ubuntu comes with.
func hasTray() bool {
	bus, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	var there bool
	err = bus.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&there)
	return err == nil && there
}
