package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/n2jsoft-public-org/airlock/internal/i18n"
)

// errNoCLI tells why the app cannot start the daemon.
var errNoCLI = i18n.NewError("desktop.daemon.no_cli")

// findCLI returns the airlock command, which starts the daemon. An app opened from the Finder gets
// a short PATH: the folders the install scripts (AIRLOCK_INSTALL_DIR, ~/.local/bin,
// %LOCALAPPDATA%\Programs\airlock), Homebrew, Scoop, winget and go install use are looked at too.
func findCLI() (string, error) {
	return lookCLI(os.Getenv, exec.LookPath)
}

func lookCLI(getenv func(string) string, lookPath func(string) (string, error)) (string, error) {
	name := "airlock"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if path, err := lookPath(name); err == nil {
		return path, nil
	}
	var dirs []string
	if dir := getenv("AIRLOCK_INSTALL_DIR"); dir != "" {
		dirs = append(dirs, dir)
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, "go", "bin"))
	}
	if runtime.GOOS == "windows" {
		local := getenv("LOCALAPPDATA")
		dirs = append(dirs, filepath.Join(local, "Programs", "airlock"), filepath.Join(local, "Microsoft", "WinGet", "Links"))
		if home, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs, filepath.Join(home, "scoop", "shims"))
		}
	} else {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	}
	for _, dir := range dirs {
		path := filepath.Join(dir, name)
		// Windows has no execute bit: airlock.exe is enough.
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0) {
			return path, nil
		}
	}
	return "", errNoCLI
}
