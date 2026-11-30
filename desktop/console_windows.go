package main

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// noConsole keeps a console command started by the app from opening a console window: the app
// has none to share, and the window shows the command's output itself.
func noConsole() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
