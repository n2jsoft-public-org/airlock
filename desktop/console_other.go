//go:build !windows

package main

import "os/exec"

// hideConsole does nothing: only Windows opens a window for a console command.
func hideConsole(*exec.Cmd) {}
