package desktop

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>

// The key under which a window keeps its view, and the view its window. They can't find each
// other in any other way: for full screen, WebKit moves the view to a window of its own.
static char opened;

// Whether the windows are on top of everything else.
static BOOL onTop;

// The window of a screen. It has no title bar: the picture fills it, and moves it.
@interface SeptPopout : NSPanel
- (void)settle;
@end

@implementation SeptPopout
// On top, it never takes the keyboard from what someone does in another app.
- (BOOL)canBecomeKeyWindow {
	return !onTop;
}
- (BOOL)canBecomeMainWindow {
	return !onTop;
}
// Puts it on top, or back among the others.
- (void)settle {
	self.level = onTop ? NSFloatingWindowLevel : NSNormalWindowLevel;
	// On all desktops, and beside the full screen of other apps.
	self.collectionBehavior = onTop
		? NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorCanJoinAllApplications
		: NSWindowCollectionBehaviorFullScreenPrimary;
	self.canHide = !onTop;
}
// This kind of window closes with Escape by itself, which someone may press once more than it
// takes to leave full screen.
- (void)cancelOperation:(id)sender {
}
@end

// What the window shows. WebKit does nothing with the first press in a window that isn't in use,
// and tells the page of no pointer over it. One on top never is in use.
@interface SeptPopoutView : WKWebView
@end

@implementation SeptPopoutView {
	NSTrackingArea *whole;
	NSPoint pressed, started;
	BOOL moves;
}
- (instancetype)initWithFrame:(NSRect)frame configuration:(WKWebViewConfiguration *)config {
	if ((self = [super initWithFrame:frame configuration:config])) {
		whole = [[[NSTrackingArea alloc] initWithRect:NSZeroRect
			options:NSTrackingMouseEnteredAndExited | NSTrackingMouseMoved | NSTrackingActiveAlways | NSTrackingInVisibleRect
			owner:self
			userInfo:nil] autorelease];
		[self addTrackingArea:whole]; // which keeps it
	}
	return self;
}
- (BOOL)acceptsFirstMouse:(NSEvent *)event {
	return YES;
}
// Tells the page what the pointer is over, see `over` in app.css. The window keeps the shape of its
// picture, which can change.
- (void)near:(NSPoint)at {
	NSString *mark = [NSString stringWithFormat:@"document.documentElement.classList.add('told');"
		"document.querySelectorAll('.near').forEach(e => e.classList.remove('near'));"
		"for (let e = document.elementFromPoint(%f, %f); e; e = e.parentElement) e.classList.add('near');"
		"(v => v ? [v.videoWidth, v.videoHeight] : [0, 0])(document.querySelector('video'))", at.x, at.y];
	[self evaluateJavaScript:mark completionHandler:^(NSArray<NSNumber *> *shape, NSError *error) {
		NSSize size = shape ? NSMakeSize(shape[0].doubleValue, shape[1].doubleValue) : NSZeroSize;
		if (size.width > 0 && size.height > 0 && [self.window isKindOfClass:SeptPopout.class]) {
			self.window.contentAspectRatio = size;
		}
	}];
}
- (NSPoint)place:(NSEvent *)event {
	return [self convertPoint:event.locationInWindow fromView:nil];
}
- (void)mouseEntered:(NSEvent *)event {
	event.trackingArea == whole ? [self near:[self place:event]] : [super mouseEntered:event];
}
- (void)mouseMoved:(NSEvent *)event {
	[self near:[self place:event]];
	[super mouseMoved:event];
}
- (void)mouseExited:(NSEvent *)event {
	event.trackingArea == whole ? [self near:NSMakePoint(-1, -1)] : [super mouseExited:event];
}
// Everything but the buttons and the volume moves the window.
- (void)mouseDown:(NSEvent *)event {
	moves = NO;
	if ([self.window isKindOfClass:SeptPopout.class]) { // and isn't the one for full screen
		if (!onTop) {
			// A click on this kind of window doesn't do that by itself.
			[self.window makeKeyAndOrderFront:nil];
			[NSApp activateIgnoringOtherApps:YES];
		}
		pressed = NSEvent.mouseLocation;
		started = self.window.frame.origin;
		NSPoint at = [self place:event];
		NSString *ask = [NSString stringWithFormat:@"!document.elementFromPoint(%f, %f)?.closest('button, label')", at.x, at.y];
		[self evaluateJavaScript:ask completionHandler:^(NSNumber *yes, NSError *error) {
			moves = yes.boolValue;
		}];
	}
	[super mouseDown:event];
}
- (void)mouseDragged:(NSEvent *)event {
	if (!moves || self.window.inLiveResize) {
		[super mouseDragged:event];
		return;
	}
	NSPoint now = NSEvent.mouseLocation;
	[self.window setFrameOrigin:NSMakePoint(started.x + now.x - pressed.x, started.y + now.y - pressed.y)];
}
// What was dragged can end anywhere, and nothing told of the way there.
- (void)mouseUp:(NSEvent *)event {
	[super mouseUp:event];
	[self near:[self place:event]];
}
@end

// Looks after the windows that the page opened. There is one for all of them.
@interface SeptPopouts : NSObject <NSWindowDelegate, WKUIDelegate>
@end

@implementation SeptPopouts
// The page closed its window.
- (void)webViewDidClose:(WKWebView *)view {
	[(NSWindow *)objc_getAssociatedObject(view, &opened) close];
}
// A picture that fills a screen takes the keyboard, so Sept has to be the app in use. WebKit takes the
// display that has the keyboard, and a window on top never does. So it can be on another one.
- (void)observeValueForKeyPath:(NSString *)path ofObject:(SeptPopoutView *)view change:(NSDictionary *)change context:(void *)context {
	NSScreen *screen = ((NSWindow *)objc_getAssociatedObject(view, &opened)).screen;
	if (view.fullscreenState == WKFullscreenStateEnteringFullscreen) {
		if (screen != nil && view.window.screen != screen) {
			[view.window setFrame:screen.frame display:NO];
		}
		[NSApp activateIgnoringOtherApps:YES];
	} else if (view.fullscreenState == WKFullscreenStateNotInFullscreen) {
		[view near:NSMakePoint(-1, -1)]; // the pointer can be anywhere by now
	}
}
- (void)windowWillClose:(NSNotification *)notification {
	NSWindow *window = notification.object;
	WKWebView *view = objc_getAssociatedObject(window, &opened);
	[window unbind:NSTitleBinding];
	window.delegate = nil;
	view.UIDelegate = nil;
	[view removeObserver:self forKeyPath:@"fullscreenState"];
	if (view.window != window) {
		[view.window close]; // ends full screen
	}
	// Lets go of the view, and the page sees that it's closed.
	[view removeFromSuperview];
	objc_setAssociatedObject(window, &opened, nil, OBJC_ASSOCIATION_RETAIN);
}
@end

static SeptPopouts *popouts;
static NSPoint nextTo;

// Shows a new window: on top in the bottom right corner, and otherwise in the middle.
static void place(SeptPopout *window, NSScreen *screen) {
	if (!onTop) {
		// Each a little further down than the one before, or they would hide each other.
		[window center];
		if (NSEqualPoints(nextTo, NSZeroPoint)) {
			nextTo = NSMakePoint(NSMinX(window.frame), NSMaxY(window.frame));
		}
		nextTo = [window cascadeTopLeftFromPoint:nextTo];
		[window makeKeyAndOrderFront:nil];
		return;
	}
	// Above those that are in the way, if there is room.
	const CGFloat gap = 16;
	NSRect area = NSInsetRect(screen.visibleFrame, gap, gap), to = window.frame;
	to.origin = NSMakePoint(NSMaxX(area) - NSWidth(to), NSMinY(area));
	for (BOOL taken = YES; taken;) {
		taken = NO;
		for (NSWindow *other in NSApp.windows) {
			if (other != window && other.visible && [other isKindOfClass:SeptPopout.class] && NSIntersectsRect(other.frame, to)) {
				to.origin.y = NSMaxY(other.frame) + gap;
				taken = YES;
			}
		}
	}
	if (NSMaxY(to) > NSMaxY(area)) {
		to.origin.y = NSMinY(area);
	}
	[window setFrameOrigin:to.origin];
	[window orderFrontRegardless];
}

typedef WKWebView *(*OpenWindow)(id, SEL, WKWebView *, WKWebViewConfiguration *, WKNavigationAction *, WKWindowFeatures *);
static OpenWindow wailsOpens; // what Wails does itself, which is nothing so far

// Without this method, WebKit opens no windows. The new view has to be made with the given
// configuration: that keeps both in one process, where they can share a stream.
static WKWebView *openPopout(id self, SEL _cmd, WKWebView *from, WKWebViewConfiguration *config,
							 WKNavigationAction *action, WKWindowFeatures *features) {
	// Only for our own page, which fills an empty window by itself. Anything else is up to Wails.
	NSString *url = action.request.URL.absoluteString;
	if (url.length > 0 && ![url isEqualToString:@"about:blank"]) {
		return wailsOpens ? wailsOpens(self, _cmd, from, config, action, features) : nil;
	}
	CGFloat width = features.width ? features.width.doubleValue : 960;
	CGFloat height = features.height ? features.height.doubleValue : 540;
	NSRect size = NSMakeRect(0, 0, width, height);
	// Of a kind that can be used without bringing Sept to the front. That can't be changed later.
	SeptPopout *window = [[SeptPopout alloc] initWithContentRect:size
		styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable |
			NSWindowStyleMaskFullSizeContentView | NSWindowStyleMaskNonactivatingPanel
		backing:NSBackingStoreBuffered
		defer:NO];
	window.releasedWhenClosed = YES;
	window.hidesOnDeactivate = NO;
	window.titlebarAppearsTransparent = YES;
	window.titleVisibility = NSWindowTitleHidden;
	for (NSWindowButton button = NSWindowCloseButton; button <= NSWindowZoomButton; button++) {
		[window standardWindowButton:button].hidden = YES;
	}
	window.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
	window.backgroundColor = NSColor.blackColor;
	window.contentMinSize = NSMakeSize(240, 135);
	window.contentAspectRatio = size.size;
	window.tabbingMode = NSWindowTabbingModeDisallowed;
	window.delegate = popouts;

	SeptPopoutView *view = [[[SeptPopoutView alloc] initWithFrame:size configuration:config] autorelease];
	view.UIDelegate = popouts;
	// The content view of a window always fills it, but isn't that any more after full screen.
	view.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
	window.contentView = view;
	objc_setAssociatedObject(window, &opened, view, OBJC_ASSOCIATION_RETAIN);
	objc_setAssociatedObject(view, &opened, window, OBJC_ASSOCIATION_ASSIGN);
	[view addObserver:popouts forKeyPath:@"fullscreenState" options:0 context:nil];
	[window bind:NSTitleBinding toObject:view withKeyPath:@"title" options:@{NSNullPlaceholderBindingOption: @"Sept"}];
	[window settle];
	place(window, from.window.screen ?: NSScreen.mainScreen);
	return view;
}

static SEL opening(void) {
	return @selector(webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:);
}

static void allowPopouts(void) {
	Class delegate = objc_getClass("WebviewWindowDelegate");
	if (delegate == nil || popouts != nil) {
		return;
	}
	popouts = [SeptPopouts new];
	wailsOpens = (OpenWindow)class_replaceMethod(delegate, opening(), (IMP)openPopout, "@@:@@@@");
}

static void keepOnTop(bool on) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (onTop == on) {
			return;
		}
		onTop = on;
		for (NSWindow *window in NSApp.windows) {
			if ([window isKindOfClass:SeptPopout.class]) {
				[(SeptPopout *)window settle];
			}
		}
	});
}

static bool opensWindows(void) {
	Class delegate = objc_getClass("WebviewWindowDelegate");
	return delegate != nil && class_getMethodImplementation(delegate, opening()) == (IMP)openPopout;
}
*/
import "C"

// prepareWindows lets the page open windows for shared screens, which Wails has no way for.
// It must run before the main window is made.
func (d *Desktop) prepareWindows() { C.allowPopouts() }

func (d *Desktop) keepOnTop(on bool) { C.keepOnTop(C.bool(on)) }

// The view does both by itself.
func (d *Desktop) movePopout(string) {}
func (d *Desktop) shapePopouts()     {}

// opensWindows is for the test, which can't use C.
func opensWindows() bool { return bool(C.opensWindows()) }
