//go:build !darwin || purego

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// revealQuietly brings window up; only macOS has a way to do it without taking the keyboard here.
func revealQuietly(window *application.WebviewWindow) { window.Show() }
