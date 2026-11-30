package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLookCLI(t *testing.T) {
	notOnPath := func(string) (string, error) { return "", errors.New("not found") }
	dir := t.TempDir()
	getenv := func(key string) string {
		if key == "AIRLOCK_INSTALL_DIR" {
			return dir
		}
		return ""
	}
	if got, err := lookCLI(getenv, notOnPath); err == nil && filepath.Dir(got) == dir {
		t.Fatalf("lookCLI() found %q in an empty folder", got)
	}
	bin := filepath.Join(dir, "airlock")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := lookCLI(getenv, notOnPath); err == nil && got == bin {
		t.Fatalf("lookCLI() took a file that is not executable: %s", got)
	}
	if err := os.Chmod(bin, 0o700); err != nil { //nolint:gosec // the test needs an executable file.
		t.Fatal(err)
	}
	if got, err := lookCLI(getenv, notOnPath); err != nil || got != bin {
		t.Fatalf("lookCLI() = %q, %v; want %q", got, err, bin)
	}
	onPath := func(string) (string, error) { return "/on/path/airlock", nil }
	if got, err := lookCLI(getenv, onPath); err != nil || got != "/on/path/airlock" {
		t.Fatalf("lookCLI() = %q, %v; want the PATH's first", got, err)
	}
}
