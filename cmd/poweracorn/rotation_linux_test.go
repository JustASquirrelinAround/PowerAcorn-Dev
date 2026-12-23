package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"poweracorn/internal/secret"
)

func TestRotationCanResume(t *testing.T) {
	for _, point := range []string{"check", "apply", "verify", "complete"} {
		t.Run(point, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0750); err != nil {
				t.Fatal(err)
			}
			live, err := lockCredentials(dir, false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = lockCredentials(dir, true); !errors.Is(err, errRotationBusy) {
				t.Fatal("rotation overlapped service")
			}
			live.Close()
			lock, err := lockCredentials(dir, true)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			if _, err = lockCredentials(dir, false); !errors.Is(err, errRotationBusy) {
				t.Fatal("service overlapped rotation")
			}
			path := filepath.Join(dir, "ssh-master.key")
			old := bytes.Repeat([]byte{11}, 32)
			if os.WriteFile(path, old, 0600) != nil || os.Chmod(path, 0640) != nil {
				t.Fatal("fixture")
			}
			failed := false
			var staged []byte
			worker := func(stage string) error {
				if stage != "check" {
					raw, err := os.ReadFile(path + ".next")
					if err != nil || len(raw) != 32 || bytes.Equal(old, raw) {
						t.Fatal("invalid staging")
					}
					if staged != nil && !bytes.Equal(staged, raw) {
						t.Fatal("replaced pending key")
					}
					staged = raw
				}
				if point == stage && !failed {
					failed = true
					return errors.New("interrupted")
				}
				return nil
			}
			err = publishKey(lock, "ssh", os.Getegid(), worker)
			if point != "complete" {
				if err == nil {
					t.Fatal("failure ignored")
				}
				if b, e := os.ReadFile(path); e != nil || !bytes.Equal(b, old) {
					t.Fatal("original not preserved")
				}
				if point == "check" {
					if _, e := os.Lstat(path + ".next"); !os.IsNotExist(e) {
						t.Fatal("published before preflight")
					}
					return
				}
				lock.Close()
				live, err = lockCredentials(dir, false)
				if err != nil {
					t.Fatal("monitoring blocked during incomplete rotation", err)
				}
				if _, e := secret.ActiveMaster(path, uint32(os.Geteuid())); e == nil {
					t.Fatal("opened incomplete store")
				}
				live.Close()
				lock, err = lockCredentials(dir, true)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
				err = publishKey(lock, "ssh", os.Getegid(), worker)
			}
			if err != nil {
				t.Fatal(err)
			}
			b, e := os.ReadFile(path)
			if e != nil || !bytes.Equal(staged, b) || !safeMaster(path, os.Geteuid(), os.Getegid()) {
				t.Fatal("incorrect final key")
			}
			if _, e = os.Lstat(path + ".next"); !os.IsNotExist(e) {
				t.Fatal("orphaned staging key")
			}
		})
	}
}

func TestRotationRejectsUnsafeInput(t *testing.T) {
	for _, args := range [][]string{{"rotate-key", "../ssh"}, {"rotate-key", "ssh", "other"}, {"credential-worker", "ssh", "bad"}} {
		if run(t.Context(), args) == nil {
			t.Fatal(args)
		}
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0750); err != nil {
		t.Fatal(err)
	}
	lock, err := lockCredentials(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	path := filepath.Join(dir, "smtp-master.key")
	if os.WriteFile(path, make([]byte, 32), 0600) != nil || os.Chmod(path, 0640) != nil || os.Symlink(path, path+".next") != nil {
		t.Fatal("fixture")
	}
	for _, name := range []string{"smtp", "ssh", "../escape"} {
		if publishKey(lock, name, os.Getegid(), func(string) error { t.Fatal("worker started"); return nil }) == nil {
			t.Fatal(name)
		}
	}
}
