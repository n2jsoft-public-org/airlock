package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// InstallDirs are the folders the install scripts (AIRLOCK_INSTALL_DIR, ~/.local/bin,
// %LOCALAPPDATA%\Programs\airlock), Homebrew, Scoop, winget and go install put commands in.
func InstallDirs(getenv func(string) string) []string {
	var dirs []string
	if dir := getenv("AIRLOCK_INSTALL_DIR"); dir != "" {
		dirs = append(dirs, dir)
	}
	home, homeErr := os.UserHomeDir()
	if homeErr == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, "go", "bin"))
	}
	if runtime.GOOS == "windows" {
		local := getenv("LOCALAPPDATA")
		dirs = append(dirs, filepath.Join(local, "Programs", "airlock"), filepath.Join(local, "Microsoft", "WinGet", "Links"))
		if homeErr == nil {
			dirs = append(dirs, filepath.Join(home, "scoop", "shims"))
		}
	} else {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	}
	return dirs
}

// ExtendPath appends the install folders missing from PATH. A process started by an app opened
// from the Finder, by launchd or by an MCP client gets a short PATH, without the AWS CLI or the
// Session Manager plugin of /usr/local/bin or Homebrew.
func ExtendPath() error {
	path := os.Getenv("PATH")
	have := map[string]bool{}
	for _, dir := range filepath.SplitList(path) {
		have[dir] = true
	}
	for _, dir := range InstallDirs(os.Getenv) {
		if !have[dir] {
			have[dir] = true
			path += string(os.PathListSeparator) + dir
		}
	}
	return os.Setenv("PATH", strings.TrimPrefix(path, string(os.PathListSeparator)))
}
