//go:build darwin && !purego

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

// orderFrontQuietly puts the window in front of the other apps' without activating airlock: the
// keyboard stays with the app the user is typing in.
static void orderFrontQuietly(void *window) {
	[(NSWindow *)window orderFrontRegardless];
}
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

// revealQuietly brings window up without taking the keyboard; clicking it then activates airlock.
func revealQuietly(window *application.WebviewWindow) {
	// Show, which does not activate the app, tells Wails the window is up: to Wails, a hidden
	// window's close button does nothing.
	window.Show()
	if native := window.NativeWindow(); native != nil {
		application.InvokeSync(func() { C.orderFrontQuietly(native) })
	}
}
