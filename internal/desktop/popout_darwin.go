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

// Looks after the windows that the page opened. There is one for all of them.
@interface SeptPopouts : NSObject <NSWindowDelegate, WKUIDelegate>
@end

@implementation SeptPopouts
// The page closed its window.
- (void)webViewDidClose:(WKWebView *)view {
	[(NSWindow *)objc_getAssociatedObject(view, &opened) close];
}
- (void)windowWillClose:(NSNotification *)notification {
	NSWindow *window = notification.object;
	WKWebView *view = objc_getAssociatedObject(window, &opened);
	[window unbind:NSTitleBinding];
	window.delegate = nil;
	view.UIDelegate = nil;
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
	NSWindow *window = [[NSWindow alloc] initWithContentRect:size
		styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
		backing:NSBackingStoreBuffered
		defer:NO]; // it releases itself when it closes
	window.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
	window.backgroundColor = NSColor.blackColor;
	window.contentMinSize = NSMakeSize(240, 135);
	window.collectionBehavior = NSWindowCollectionBehaviorFullScreenPrimary;
	window.tabbingMode = NSWindowTabbingModeDisallowed;
	window.delegate = popouts;

	WKWebView *view = [[[WKWebView alloc] initWithFrame:size configuration:config] autorelease];
	view.UIDelegate = popouts;
	// The content view of a window always fills it, but isn't that any more after full screen.
	view.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
	window.contentView = view;
	objc_setAssociatedObject(window, &opened, view, OBJC_ASSOCIATION_RETAIN);
	objc_setAssociatedObject(view, &opened, window, OBJC_ASSOCIATION_ASSIGN);
	[window bind:NSTitleBinding toObject:view withKeyPath:@"title" options:@{NSNullPlaceholderBindingOption: @"Sept"}];

	// Each a little further down than the one before, or they would hide each other.
	[window center];
	if (NSEqualPoints(nextTo, NSZeroPoint)) {
		nextTo = NSMakePoint(NSMinX(window.frame), NSMaxY(window.frame));
	}
	nextTo = [window cascadeTopLeftFromPoint:nextTo];
	[window makeKeyAndOrderFront:nil];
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

static bool opensWindows(void) {
	Class delegate = objc_getClass("WebviewWindowDelegate");
	return delegate != nil && class_getMethodImplementation(delegate, opening()) == (IMP)openPopout;
}
*/
import "C"

// AllowPopouts lets the page open windows for shared screens, which Wails has no way for.
// It must run before the window is made.
func AllowPopouts() { C.allowPopouts() }

// opensWindows is for the test, which can't use C.
func opensWindows() bool { return bool(C.opensWindows()) }
