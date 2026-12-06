//go:build darwin && !nogui

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices

#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#import <stdatomic.h>

static _Atomic pid_t gPrevAppPID = 0;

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

static int promptsRestoreFrontApp(void) {
	@autoreleasepool {
		pid_t target = atomic_exchange(&gPrevAppPID, 0);
		pid_t selfPID = [[NSProcessInfo processInfo] processIdentifier];
		if (target <= 0 || target == selfPID) {
			return 0;
		}
		NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:target];
		if (app == nil || app.terminated) {
			return 0;
		}
		if (@available(macOS 14.0, *)) {
			[NSApp yieldActivationToApplication:app];
			return [app activateWithOptions:0] ? 1 : 0;
		}
		#pragma clang diagnostic push
		#pragma clang diagnostic ignored "-Wdeprecated-declarations"
		return [app activateWithOptions:NSApplicationActivateIgnoringOtherApps] ? 1 : 0;
		#pragma clang diagnostic pop
	}
}

static void promptsSendCmdV(void) {
	CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (src == NULL) {
		return;
	}
	CGEventRef down = CGEventCreateKeyboardEvent(src, (CGKeyCode)9, true);
	CGEventRef up = CGEventCreateKeyboardEvent(src, (CGKeyCode)9, false);
	if (down != NULL) {
		CGEventSetFlags(down, kCGEventFlagMaskCommand);
		CGEventPost(kCGHIDEventTap, down);
		CFRelease(down);
	}
	if (up != NULL) {
		CGEventSetFlags(up, kCGEventFlagMaskCommand);
		CGEventPost(kCGHIDEventTap, up);
		CFRelease(up);
	}
	CFRelease(src);
}
*/
import "C"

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

func restoreFrontApp() bool {
	return C.promptsRestoreFrontApp() != 0
}

func sendCmdV() {
	C.promptsSendCmdV()
}
