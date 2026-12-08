package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/platform"
)

// errNoCLI tells why the app cannot start the daemon.
var errNoCLI = i18n.NewError("desktop.daemon.no_cli")

// findCLI returns the airlock command, which starts the daemon. An app opened from the Finder gets
// a short PATH: the folders of platform.InstallDirs are looked at too.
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
	for _, dir := range platform.InstallDirs(getenv) {
		path := filepath.Join(dir, name)
		// Windows has no execute bit: airlock.exe is enough.
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0) {
			return path, nil
		}
	}
	return "", errNoCLI
}
