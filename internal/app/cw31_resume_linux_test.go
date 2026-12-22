//go:build linux

package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVolatileForecastStateDirectory(t *testing.T) {
	root := t.TempDir()
	path := privateForecastResumePath(root, "/synthetic/crossing-watch")
	if path == "" || path != privateForecastResumePath(root, "/synthetic/crossing-watch") {
		t.Fatal("private state path must be stable across restarts")
	}
	dir := filepath.Dir(path)
	info, err := os.Lstat(dir)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("private dir: %v %v", info, err)
	}
	if err = os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if path := privateForecastResumePath(root, "/synthetic/crossing-watch"); path != "" {
		t.Fatal("unsafe dir accepted")
	}
	if err = os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if err = os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
	if path := privateForecastResumePath(root, "/synthetic/crossing-watch"); path != "" {
		t.Fatal("symlink accepted")
	}
}
