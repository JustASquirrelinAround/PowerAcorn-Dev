package web

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"syscall"
)

const maxStateFile = 160 << 10

func readState(dir, name string, target any) error {
	if dir == "" {
		return errors.New("missing web state directory")
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- Fixed filename in the web service's private state directory.
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("invalid web state file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStateFile+1))
	if err != nil {
		return err
	}
	if len(data) > maxStateFile {
		return errors.New("web state file exceeds size limit")
	}
	return json.Unmarshal(data, target)
}

func writeState(dir, name string, value any) error {
	parent, err := os.Open(dir) // #nosec G304 -- Private state directory set by the installed service.
	if err != nil {
		return err
	}
	defer parent.Close()
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) >= maxStateFile {
		return errors.New("web state file exceeds size limit")
	}
	f, err := os.CreateTemp(dir, ".web-state-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	// The rename is already visible. Callers must install the new in-memory
	// password and access policy even if crash durability cannot be confirmed.
	if err := parent.Sync(); err != nil {
		log.Printf("could not sync web state directory after replacing %s: %v", name, err)
	}
	return nil
}
