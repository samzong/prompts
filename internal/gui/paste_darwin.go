//go:build darwin

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices

#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#import <stdatomic.h>
#include <unistd.h>

static _Atomic pid_t gPrevAppPID = 0;

typedef struct {
	double fx, fy, fw, fh;
	double vx, vy, vw, vh;
} PromptsScreenRect;

static int promptsAXTrusted(int prompt) {
	@autoreleasepool {
		if (!prompt) {
			return AXIsProcessTrusted() ? 1 : 0;
		}
		CFStringRef keys[] = { kAXTrustedCheckOptionPrompt };
		CFTypeRef vals[] = { kCFBooleanTrue };
		CFDictionaryRef opts = CFDictionaryCreate(
			kCFAllocatorDefault,
			(const void **)keys,
			(const void **)vals,
			1,
			&kCFTypeDictionaryKeyCallBacks,
			&kCFTypeDictionaryValueCallBacks
		);
		Boolean trusted = AXIsProcessTrustedWithOptions(opts);
		if (opts != NULL) {
			CFRelease(opts);
		}
		return trusted ? 1 : 0;
	}
}

static void promptsRememberFrontApp(void) {
	@autoreleasepool {
		NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
		pid_t selfPID = [[NSProcessInfo processInfo] processIdentifier];
		if (front == nil || front.processIdentifier == selfPID) {
			atomic_store(&gPrevAppPID, 0);
			return;
		}
		atomic_store(&gPrevAppPID, front.processIdentifier);
	}
}

static void promptsClearFrontApp(void) {
	atomic_store(&gPrevAppPID, 0);
}

static pid_t promptsTakeFrontApp(void) {
	pid_t target = atomic_exchange(&gPrevAppPID, 0);
	if (target <= 0 || target == getpid()) {
		return 0;
	}
	return target;
}

static int promptsActivateApp(pid_t target) {
	@autoreleasepool {
		if (target <= 0) {
			return 0;
		}
		NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:target];
		if (app == nil || app.terminated) {
			return 0;
		}
		if ([NSApp isActive]) {
			if (@available(macOS 14.0, *)) {
				[NSApp yieldActivationToApplication:app];
				return [app activateWithOptions:0] ? 1 : 0;
			}
			#pragma clang diagnostic push
			#pragma clang diagnostic ignored "-Wdeprecated-declarations"
			return [app activateWithOptions:NSApplicationActivateIgnoringOtherApps] ? 1 : 0;
			#pragma clang diagnostic pop
		}
		if (@available(macOS 14.0, *)) {
			if ([app activateWithOptions:0]) {
				return 1;
			}
		} else {
			#pragma clang diagnostic push
			#pragma clang diagnostic ignored "-Wdeprecated-declarations"
			if ([app activateWithOptions:NSApplicationActivateIgnoringOtherApps]) {
				return 1;
			}
			#pragma clang diagnostic pop
		}
		return app.active ? 1 : 0;
	}
}

static void promptsSendCmdV(void) {
	CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStatePrivate);
	if (src == NULL) {
		return;
	}
	CGEventRef down = CGEventCreateKeyboardEvent(src, (CGKeyCode)9, true);
	CGEventRef up = CGEventCreateKeyboardEvent(src, (CGKeyCode)9, false);
	if (down != NULL) {
		CGEventSetFlags(down, kCGEventFlagMaskCommand);
		CGEventPost(kCGSessionEventTap, down);
		CFRelease(down);
	}
	usleep(12000);
	if (up != NULL) {
		CGEventSetFlags(up, kCGEventFlagMaskCommand);
		CGEventPost(kCGSessionEventTap, up);
		CFRelease(up);
	}
	CFRelease(src);
}

static PromptsScreenRect promptsMakeScreenRect(NSScreen *screen) {
	PromptsScreenRect r = {0, 0, 0, 0, 0, 0, 0, 0};
	if (screen == nil) {
		return r;
	}
	NSRect f = screen.frame;
	NSRect v = screen.visibleFrame;
	r.fx = f.origin.x;
	r.fy = f.origin.y;
	r.fw = f.size.width;
	r.fh = f.size.height;
	r.vx = v.origin.x;
	r.vy = v.origin.y;
	r.vw = v.size.width;
	r.vh = v.size.height;
	return r;
}

static int promptsQueryScreens(PromptsScreenRect *out, int maxOut, double *mouseX, double *mouseY, PromptsScreenRect *fallback) {
	@autoreleasepool {
		NSPoint mouse = [NSEvent mouseLocation];
		if (mouseX != NULL) {
			*mouseX = mouse.x;
		}
		if (mouseY != NULL) {
			*mouseY = mouse.y;
		}
		NSArray<NSScreen *> *screens = [NSScreen screens];
		NSScreen *fb = [NSScreen mainScreen];
		if (fb == nil && screens.count > 0) {
			fb = screens.firstObject;
		}
		if (fallback != NULL) {
			*fallback = promptsMakeScreenRect(fb);
		}
		int n = 0;
		for (NSScreen *s in screens) {
			if (n >= maxOut) {
				break;
			}
			out[n++] = promptsMakeScreenRect(s);
		}
		return n;
	}
}

static NSView *promptsFindWebView(NSView *root) {
	if (root == nil) {
		return nil;
	}
	Class wkClass = NSClassFromString(@"WKWebView");
	if (wkClass != nil && [root isKindOfClass:wkClass]) {
		return root;
	}
	for (NSView *sub in root.subviews) {
		NSView *found = promptsFindWebView(sub);
		if (found != nil) {
			return found;
		}
	}
	return nil;
}

static void promptsConfigurePicker(void *nsWindowPtr) {
	@autoreleasepool {
		if (nsWindowPtr == NULL) {
			return;
		}
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		if ([window isKindOfClass:[NSPanel class]]) {
			NSPanel *panel = (NSPanel *)window;
			panel.floatingPanel = YES;
			panel.worksWhenModal = YES;
			panel.hidesOnDeactivate = NO;
		}
		window.level = NSPopUpMenuWindowLevel;
		window.collectionBehavior =
			NSWindowCollectionBehaviorCanJoinAllSpaces |
			NSWindowCollectionBehaviorFullScreenAuxiliary |
			NSWindowCollectionBehaviorTransient |
			NSWindowCollectionBehaviorIgnoresCycle;
	}
}

static void promptsSetWindowFrame(void *nsWindowPtr, double x, double y, double w, double h) {
	@autoreleasepool {
		if (nsWindowPtr == NULL) {
			return;
		}
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		[window setFrame:NSMakeRect(x, y, w, h) display:YES animate:NO];
	}
}

static void promptsPresentPicker(void *nsWindowPtr, double x, double y, double w, double h) {
	@autoreleasepool {
		if (nsWindowPtr == NULL) {
			return;
		}
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		promptsConfigurePicker(nsWindowPtr);
		promptsSetWindowFrame(nsWindowPtr, x, y, w, h);
		if (NSApp != nil && [NSApp isHidden]) {
			[NSApp unhideWithoutActivation];
		}
		[window orderFrontRegardless];
		[window makeKeyWindow];
		NSView *wv = promptsFindWebView(window.contentView);
		if (wv != nil) {
			[window makeFirstResponder:wv];
		}
	}
}

static void promptsPrepareMainWindow(void) {
	@autoreleasepool {
		if (NSApp == nil) {
			return;
		}
		if ([NSApp activationPolicy] != NSApplicationActivationPolicyRegular) {
			[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		}
		if ([NSApp isHidden]) {
			[NSApp unhide:nil];
		}
	}
}

static void promptsFocusMainWindow(void *nsWindowPtr) {
	@autoreleasepool {
		if (NSApp == nil) {
			return;
		}
		promptsPrepareMainWindow();
		if (@available(macOS 14.0, *)) {
			[NSApp activate];
		} else {
			#pragma clang diagnostic push
			#pragma clang diagnostic ignored "-Wdeprecated-declarations"
			[NSApp activateIgnoringOtherApps:YES];
			#pragma clang diagnostic pop
		}
		if (nsWindowPtr != NULL) {
			NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
			[window makeKeyAndOrderFront:nil];
		}
	}
}

static void promptsSyncAccessoryIfNoRegularWindow(void) {
	@autoreleasepool {
		if (NSApp == nil) {
			return;
		}
		BOOL pickerVisible = NO;
		for (NSWindow *win in [NSApp windows]) {
			if ([win isKindOfClass:[NSPanel class]]) {
				if ([win isVisible]) {
					pickerVisible = YES;
				}
				continue;
			}
			if ([win isVisible] || [win isMiniaturized]) {
				return;
			}
		}
		if (!pickerVisible && [NSApp isActive]) {
			[NSApp hide:nil];
		}
		if ([NSApp activationPolicy] != NSApplicationActivationPolicyAccessory) {
			[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
		}
	}
}

static void promptsHideFromDockOnClose(void *nsWindowPtr) {
	@autoreleasepool {
		if (nsWindowPtr == NULL) {
			dispatch_async(dispatch_get_main_queue(), ^{
				promptsSyncAccessoryIfNoRegularWindow();
			});
			return;
		}
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		__block id token = nil;
		token = [[NSNotificationCenter defaultCenter]
			addObserverForName:NSWindowWillCloseNotification
			object:window
			queue:[NSOperationQueue mainQueue]
			usingBlock:^(NSNotification *note) {
				(void)note;
				if (token != nil) {
					[[NSNotificationCenter defaultCenter] removeObserver:token];
					token = nil;
				}
				dispatch_async(dispatch_get_main_queue(), ^{
					promptsSyncAccessoryIfNoRegularWindow();
				});
			}];
	}
}
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

func (h *host) setupTray() {}

func prepareMainWindow() {
	C.promptsPrepareMainWindow()
}

func focusMainWindow(w *application.WebviewWindow) {
	if w == nil {
		return
	}
	C.promptsFocusMainWindow(w.NativeWindow())
}

func hideDockOnMainClose(w *application.WebviewWindow) {
	if w == nil {
		return
	}
	ptr := w.NativeWindow()
	application.InvokeSync(func() {
		C.promptsHideFromDockOnClose(ptr)
	})
}

func axTrusted(prompt bool) bool {
	p := 0
	if prompt {
		p = 1
	}
	return C.promptsAXTrusted(C.int(p)) != 0
}

func rememberFrontApp() {
	C.promptsRememberFrontApp()
}

func clearFrontApp() {
	C.promptsClearFrontApp()
}

func takeFrontApp() int32 {
	return int32(C.promptsTakeFrontApp())
}

func activateApp(pid int32) bool {
	return C.promptsActivateApp(C.pid_t(pid)) != 0
}

func sendCmdV() {
	C.promptsSendCmdV()
}

func configurePicker(w *application.WebviewWindow) {
	if w == nil {
		return
	}
	if ptr := w.NativeWindow(); ptr != nil {
		C.promptsConfigurePicker(ptr)
	}
}

func activePickerFrame() (rect, bool) {
	var raw [16]C.PromptsScreenRect
	var fb C.PromptsScreenRect
	var mx, my C.double
	n := int(C.promptsQueryScreens(&raw[0], C.int(len(raw)), &mx, &my, &fb))
	screens := make([]screenBounds, 0, n)
	for i := 0; i < n; i++ {
		screens = append(screens, toScreenBounds(raw[i]))
	}
	target := pickActiveScreen(screens, float64(mx), float64(my), toScreenBounds(fb))
	work := target.workArea()
	if work.w <= 0 || work.h <= 0 {
		return rect{}, false
	}
	return computePickerFrame(work), true
}

func repositionPicker(w *application.WebviewWindow) {
	if w == nil {
		return
	}
	ptr := w.NativeWindow()
	if ptr == nil {
		w.Center()
		return
	}
	frame, ok := activePickerFrame()
	if !ok {
		return
	}
	C.promptsSetWindowFrame(ptr, C.double(frame.x), C.double(frame.y), C.double(frame.w), C.double(frame.h))
}

func presentPicker(w *application.WebviewWindow) {
	if w == nil {
		return
	}
	ptr := w.NativeWindow()
	if ptr == nil {
		w.Center()
		w.Show()
		w.Focus()
		return
	}
	frame, ok := activePickerFrame()
	if !ok {
		w.Center()
		w.Show()
		w.Focus()
		return
	}
	C.promptsPresentPicker(ptr, C.double(frame.x), C.double(frame.y), C.double(frame.w), C.double(frame.h))
}

func toScreenBounds(r C.PromptsScreenRect) screenBounds {
	return screenBounds{
		frame:   rect{x: float64(r.fx), y: float64(r.fy), w: float64(r.fw), h: float64(r.fh)},
		visible: rect{x: float64(r.vx), y: float64(r.vy), w: float64(r.vw), h: float64(r.vh)},
	}
}
