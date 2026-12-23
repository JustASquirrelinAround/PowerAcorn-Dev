package tempfiles

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSweep(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-25 * time.Hour)
	path := func(name string) string { return filepath.Join(dir, name) }
	for _, n := range []string{".tmp-12", ".tmp-13", ".tmp-14", ".tmp-me", "other"} {
		if err := os.WriteFile(path(n), nil, 0600); err != nil {
			t.Fatal(err)
		}
		if n != ".tmp-13" {
			if err := os.Chtimes(path(n), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	if os.Link(path(".tmp-14"), path("journal")) != nil || os.Symlink(path("other"), path(".tmp-15")) != nil {
		t.Fatal("links")
	}
	Sweep(dir, ".tmp-")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 6 {
		t.Fatal(files, err)
	}
	if _, err := os.Stat(path(".tmp-12")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestSweepNative(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	for _, name := range []string{".native-1", ".native-2", ".native-3", "before-native-1", "pending-native"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "token")
		if name == ".native-2" {
			file = filepath.Join(dir, "operator-note")
		}
		if err := os.WriteFile(file, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if name != ".native-3" {
			for _, path := range []string{file, dir} {
				if err := os.Chtimes(path, old, old); err != nil {
					t.Fatal(err)
				}
			}
		}
		SweepNative(root)
		if _, err := os.Lstat(file); os.IsNotExist(err) != (name == ".native-1") {
			t.Fatal(name, err)
		}
	}
}
