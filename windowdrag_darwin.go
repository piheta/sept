//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>

static NSWindow *moving;
static NSTimeInterval pressedWhen;
static NSPoint pressedAt;
static NSRect started;
// The edges a press close to the border resizes from. With none of them, it moves the window.
static BOOL top, left, right;
static id following;

// macOS resizes only within a point or two of an edge, where its cursor shows. Presses
// a little further in resize too, from this far in at the edges and this far at the
// corners, so that a near miss doesn't move the window.
static const CGFloat EDGE = 6, CORNER = 14;

static CGFloat clamp(CGFloat value, CGFloat low, CGFloat high) {
	return MAX(low, MIN(value, high));
}

static void stopMoving(void) {
	[moving release];
	moving = nil;
}

static void follow(void) {
	NSPoint now = [NSEvent mouseLocation];
	CGFloat dx = now.x - pressedAt.x, dy = now.y - pressedAt.y;
	if (top || left || right) {
		NSRect to = started;
		NSSize min = moving.minSize, max = moving.maxSize;
		if (top) {
			to.size.height = clamp(started.size.height + dy, min.height, max.height);
			// Not under the menu bar.
			NSScreen *screen = moving.screen;
			if (screen != nil) {
				to.size.height = MIN(to.size.height, NSMaxY(screen.visibleFrame) - to.origin.y);
			}
		}
		if (right) {
			to.size.width = clamp(started.size.width + dx, min.width, max.width);
		}
		if (left) {
			to.size.width = clamp(started.size.width - dx, min.width, max.width);
			to.origin.x = NSMaxX(started) - to.size.width;
		}
		[moving setFrame:to display:YES];
		return;
	}
	NSRect to = moving.frame;
	to.origin = NSMakePoint(started.origin.x + dx, started.origin.y + dy);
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
// 27. The window follows the pointer until the button comes up. Close to an edge,
// the edge follows it instead.
static void moveWindow(NSWindow *self, SEL _cmd, NSEvent *event) {
	if (event == nil || !([NSEvent pressedMouseButtons] & 1)) {
		return;
	}
	// The top of the window and the page can both ask for the same press.
	if (moving == self && event.timestamp == pressedWhen) {
		return;
	}
	// On the edge itself, and just outside it, macOS resizes the window. Doing anything
	// as well makes the two fight.
	NSPoint at = event.locationInWindow;
	NSView *frame = self.contentView.superview;
	if (self.inLiveResize || !NSPointInRect(at, NSMakeRect(0, 0, NSWidth(self.frame), NSHeight(self.frame))) ||
		[frame hitTest:[frame convertPoint:at fromView:nil]] == frame) {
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
				// macOS can start resizing for the same press, after the page asked to move.
				if (moving.inLiveResize) {
					stopMoving();
				} else {
					follow();
				}
			}
			return e;
		}] retain];
	}
	stopMoving();
	moving = [self retain];
	pressedWhen = event.timestamp;
	// From where the press was: the page only asks once the pointer has moved on.
	pressedAt = [self convertRectToScreen:NSMakeRect(at.x, at.y, 0, 0)].origin;
	started = self.frame;
	CGFloat fromTop = NSHeight(started) - at.y, fromLeft = at.x, fromRight = NSWidth(started) - at.x;
	BOOL corner = fromTop < CORNER && (fromLeft < CORNER || fromRight < CORNER);
	BOOL resizable = (self.styleMask & NSWindowStyleMaskResizable) && !(self.styleMask & NSWindowStyleMaskFullScreen);
	top = resizable && (fromTop < EDGE || corner);
	left = resizable && (fromLeft < EDGE || (corner && fromLeft < CORNER));
	right = resizable && (fromRight < EDGE || (corner && fromRight < CORNER));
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
