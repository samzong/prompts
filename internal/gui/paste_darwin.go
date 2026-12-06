//go:build darwin && !nogui

package gui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices

#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>

static pid_t gPrevAppPID = 0;

static int promptsAXTrusted(int prompt) {
	if (!prompt) {
		return AXIsProcessTrusted() ? 1 : 0;
	}
	NSDictionary *opts = @{(__bridge id)kAXTrustedCheckOptionPrompt: @YES};
	return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)opts) ? 1 : 0;
}

static void promptsRememberFrontApp(void) {
	NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
	if (front == nil) {
		return;
	}
	pid_t selfPID = [[NSProcessInfo processInfo] processIdentifier];
	if (front.processIdentifier != selfPID) {
		gPrevAppPID = front.processIdentifier;
	}
}

static void promptsRestoreFrontApp(void) {
	pid_t target = gPrevAppPID;
	gPrevAppPID = 0;
	if (target <= 0) {
		return;
	}
	NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:target];
	if (app != nil) {
		[app activateWithOptions:0];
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

func restoreFrontApp() {
	C.promptsRestoreFrontApp()
}

func sendCmdV() {
	C.promptsSendCmdV()
}
