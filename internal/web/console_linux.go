package web

import (
	"errors"
	"os"
	"syscall"
)

// Serialize settings updates and shutdown activation.
func lockSettings(dir string) (*os.File, error) {
	f, err := os.Open(dir) // #nosec G304 -- installed web state directory
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}
