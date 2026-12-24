//go:build darwin && !server

package desktop

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

extern void septOpened(void);

// macOS says why it started an app in the event that opens it, which is only at hand
// while the app finishes launching. The window has been made by then.
static void watchLaunch(void) {
	[[NSNotificationCenter defaultCenter] addObserverForName:NSApplicationDidFinishLaunchingNotification
		object:nil queue:nil usingBlock:^(NSNotification *note) {
		NSAppleEventDescriptor *event = [[NSAppleEventManager sharedAppleEventManager] currentAppleEvent];
		if (event.eventID != kAEOpenApplication ||
			[event paramDescriptorForKeyword:keyAEPropData].enumCodeValue != keyAELaunchedAsLogInItem) {
			septOpened();
		}
	}];
}
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

var opened func()

// startsHidden is true if this may be a start at login. If it isn't, whenOpened shows the
// window right after.
func startsHidden() bool {
	on, err := application.Get().Autostart.IsEnabled()
	return err == nil && on
}

// whenOpened calls show if someone opened Sept, and not the system at login.
func whenOpened(show func()) {
	opened = show
	C.watchLaunch()
}

//export septOpened
func septOpened() { go opened() } // the main thread has to finish launching first

func hasTray() bool { return true }

// showIcon puts Sept in the Dock. It starts without that in the background, because a Mac
// would bring it to the front.
func showIcon() { icon.ShowAppIcon() }
