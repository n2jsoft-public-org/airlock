//go:build darwin

package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// launchAgentLabel names the app's LaunchAgent: the bundle identifier of Info.plist.
const launchAgentLabel = "org.n2jsoft.airlock.desktop"

// newAutostarter starts the app at login with a LaunchAgent: from a bundle, Wails registers it
// with SMAppService, which launches it without arguments, so its window would open at each login.
func newAutostarter(*application.App) autostarter {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return launchAgent{path: filepath.Join(home, "Library", "LaunchAgents", launchAgentLabel+".plist")}
}

// launchAgent is a LaunchAgent plist starting the app at login.
type launchAgent struct{ path string }

func (l launchAgent) EnableWithOptions(opts application.AutostartOptions) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(l.path, launchAgentPlist(append([]string{exe}, opts.Arguments...)), 0o644) //nolint:gosec // launchd reads it
}

func (l launchAgent) Disable() error {
	if err := os.Remove(l.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (l launchAgent) IsEnabled() (bool, error) {
	_, err := os.Stat(l.path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// launchAgentPlist runs args once at login, in the user's graphical session.
func launchAgentPlist(args []string) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + launchAgentLabel + `</string>
	<key>ProgramArguments</key>
	<array>
`)
	for _, arg := range args {
		b.WriteString("\t\t<string>")
		_ = xml.EscapeText(&b, []byte(arg)) //nolint:errcheck // a bytes.Buffer does not fail
		b.WriteString("</string>\n")
	}
	b.WriteString(`	</array>
	<key>RunAtLoad</key><true/>
	<key>LimitLoadToSessionType</key><string>Aqua</string>
	<key>ProcessType</key><string>Interactive</string>
</dict>
</plist>
`)
	return b.Bytes()
}
