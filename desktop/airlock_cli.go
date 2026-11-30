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
// a short PATH: the folders the install script (AIRLOCK_INSTALL_DIR, ~/.local/bin), Homebrew and go
// install use are looked at too.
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
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	for _, dir := range dirs {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return path, nil
		}
	}
	return "", errNoCLI
}
