package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateStateRejectsLinksAndOversizedReplacements(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("missing", filepath.Join(dir, monitorAccessFile)); err != nil {
		t.Fatal(err)
	}
	var access monitorAccess
	access.load(dir)
	if !access.required() {
		t.Fatal("dangling link reopened guest access")
	}
	if err := writeState(dir, monitorAccessFile, true); err != nil {
		t.Fatal(err)
	}
	if err := writeState(dir, monitorAccessFile, strings.Repeat("x", maxStateFile)); err == nil {
		t.Fatal("saved oversized state")
	}
	var saved bool
	if err := readState(dir, monitorAccessFile, &saved); err != nil || !saved {
		t.Fatal("prior state lost", err)
	}
	if err := writeState(dir, settingsFile, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	store := settingsStore{dir: dir}
	if _, err := store.load(); err == nil {
		t.Fatal("accepted incomplete stored settings")
	}
}
