//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/message.h>
#import <objc/runtime.h>

static IMP makeWebView;

// Writing Tools, and the Siri button that comes with them on macOS 27, pop up over
// the page whenever text is selected or a field is pressed. Each web view is made
// without them. macOS 15 is the first to have the setting, so older ones skip it.
static id withoutWritingTools(id self, SEL _cmd, NSRect frame, WKWebViewConfiguration *config) {
	SEL behaviour = NSSelectorFromString(@"setWritingToolsBehavior:");
	if ([config respondsToSelector:behaviour]) {
		// NSWritingToolsBehaviorNone. The SDK only names it for apps that need macOS 15.
		((void (*)(id, SEL, NSInteger))objc_msgSend)(config, behaviour, -1);
	}
	return ((id (*)(id, SEL, NSRect, WKWebViewConfiguration *))makeWebView)(self, _cmd, frame, config);
}

// macOS also asks the web view itself before it puts a button next to selected text, and
// WebKit says yes whatever the setting is.
static BOOL noWritingToolsButton(id self, SEL _cmd) { return NO; }

// A trackpad reports its pressure for as long as it's pressed. While text is selected,
// WebKit takes that for hovering, and whatever the pointer passes stays lit until it comes
// back. The page has no use for pressure.
static void ignorePressure(id self, SEL _cmd, NSEvent *event) {}

static void adjustWebView(void) {
	class_replaceMethod([WKWebView class], NSSelectorFromString(@"allowsWritingToolsAffordance"),
						(IMP)noWritingToolsButton, "B@:");
	class_replaceMethod([WKWebView class], @selector(pressureChangeWithEvent:), (IMP)ignorePressure, "v@:@");
	Method init = class_getInstanceMethod([WKWebView class], @selector(initWithFrame:configuration:));
	if (init && !makeWebView) {
		makeWebView = method_setImplementation(init, (IMP)withoutWritingTools);
	}
}
*/
import "C"

// adjustWebView keeps Writing Tools and the Siri button out of the window, and hovering
// right while text is selected. It must run before the window is made.
func adjustWebView() { C.adjustWebView() }
