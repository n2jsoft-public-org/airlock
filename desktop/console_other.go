//go:build !windows

package main

import "syscall"

// noConsole returns no attributes: only Windows opens a window for a console command.
func noConsole() *syscall.SysProcAttr { return nil }
