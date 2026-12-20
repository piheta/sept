//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>

static NSWindow *moving;
static NSTimeInterval pressedWhen;
static NSPoint pressedAt, startedAt;
static id following;

static void stopMoving(void) {
	[moving release];
	moving = nil;
}

static void follow(void) {
	NSPoint now = [NSEvent mouseLocation];
	NSRect to = moving.frame;
	to.origin = NSMakePoint(startedAt.x + now.x - pressedAt.x, startedAt.y + now.y - pressedAt.y);
	// Keep the top of the window below the menu bar of the screen the pointer is on.
	for (NSScreen *screen in NSScreen.screens) {
		if (NSMouseInRect(now, screen.frame, NO)) {
			to = [moving constrainFrameRect:to toScreen:screen];
			break;
		}
	}
	[moving setFrameOrigin:to.origin];
}

// moveWindow stands in for performWindowDragWithEvent:, which does nothing on macOS
// 27. The window follows the pointer until the button comes up.
static void moveWindow(NSWindow *self, SEL _cmd, NSEvent *event) {
	if (event == nil || !([NSEvent pressedMouseButtons] & 1)) {
		return;
	}
	// The top of the window and the page can both ask for the same press.
	if (moving == self && event.timestamp == pressedWhen) {
		return;
	}
	// On the edge itself macOS resizes the window.
	NSView *frame = self.contentView.superview;
	if ([frame hitTest:[frame convertPoint:event.locationInWindow fromView:nil]] == frame) {
		return;
	}
	if (following == nil) {
		NSEventMask mask = NSEventMaskLeftMouseDown | NSEventMaskLeftMouseDragged | NSEventMaskLeftMouseUp;
		following = [[NSEvent addLocalMonitorForEventsMatchingMask:mask handler:^NSEvent *(NSEvent *e) {
			if (moving == nil) {
				return e;
			}
			if (e.type == NSEventTypeLeftMouseUp || !([NSEvent pressedMouseButtons] & 1) ||
				(e.type == NSEventTypeLeftMouseDown && e.timestamp != pressedWhen)) {
				stopMoving();
			} else if (e.type == NSEventTypeLeftMouseDragged) {
				follow();
			}
			return e;
		}] retain];
	}
	stopMoving();
	moving = [self retain];
	pressedWhen = event.timestamp;
	// From where the press was: the page only asks once the pointer has moved on.
	pressedAt = [self convertRectToScreen:NSMakeRect(event.locationInWindow.x, event.locationInWindow.y, 0, 0)].origin;
	startedAt = self.frame.origin;
	follow();
}

static void fixWindowDrag(void) {
	if (NSProcessInfo.processInfo.operatingSystemVersion.majorVersion < 27) {
		return;
	}
	Class window = objc_getClass("WebviewWindow");
	if (window != nil) {
		class_replaceMethod(window, @selector(performWindowDragWithEvent:), (IMP)moveWindow, "v@:@");
	}
}
*/
import "C"

// fixWindowDrag makes the window move when it is dragged by its top, or by the
// parts of the page meant for that, on macOS 27 and later.
func fixWindowDrag() { C.fixWindowDrag() }
