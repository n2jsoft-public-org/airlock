//go:build !darwin

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// newAutostarter starts the app at login the platform's way (XDG autostart, the Run key).
func newAutostarter(app *application.App) autostarter { return app.Autostart }
