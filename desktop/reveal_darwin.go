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
	native := window.NativeWindow()
	if native == nil {
		window.Show()
		return
	}
	application.InvokeSync(func() { C.orderFrontQuietly(native) })
}
