package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtendPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AIRLOCK_INSTALL_DIR", dir)
	t.Setenv("PATH", "/usr/bin"+string(os.PathListSeparator)+dir)
	if err := ExtendPath(); err != nil {
		t.Fatal(err)
	}
	got := filepath.SplitList(os.Getenv("PATH"))
	if got[0] != "/usr/bin" || got[1] != dir {
		t.Fatalf("PATH = %v; want the existing folders first", got)
	}
	seen := map[string]int{}
	for _, d := range got {
		seen[d]++
	}
	for _, d := range InstallDirs(os.Getenv) {
		if seen[d] != 1 {
			t.Fatalf("PATH = %v; want %s once", got, d)
		}
	}
}
