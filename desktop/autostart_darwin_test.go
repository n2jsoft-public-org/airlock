//go:build darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestLaunchAgent(t *testing.T) {
	agent := launchAgent{path: filepath.Join(t.TempDir(), "LaunchAgents", launchAgentLabel+".plist")}
	if on, err := agent.IsEnabled(); on || err != nil {
		t.Fatalf("IsEnabled() = %v, %v before Enable", on, err)
	}
	if err := agent.EnableWithOptions(application.AutostartOptions{Arguments: []string{hiddenFlag}}); err != nil {
		t.Fatal(err)
	}
	if on, err := agent.IsEnabled(); !on || err != nil {
		t.Fatalf("IsEnabled() = %v, %v after Enable", on, err)
	}
	if out, err := exec.Command("plutil", "-lint", agent.path).CombinedOutput(); err != nil { //nolint:gosec // a temp file of the test
		t.Fatalf("plutil: %v: %s", err, out)
	}
	body, err := os.ReadFile(agent.path)
	if err != nil || !strings.Contains(string(body), "<string>"+hiddenFlag+"</string>") {
		t.Fatalf("plist lacks %s: %s, %v", hiddenFlag, body, err)
	}
	for range 2 { // Disable twice: the second finds nothing to remove
		if err := agent.Disable(); err != nil {
			t.Fatal(err)
		}
	}
	if on, err := agent.IsEnabled(); on || err != nil {
		t.Fatalf("IsEnabled() = %v, %v after Disable", on, err)
	}
}
