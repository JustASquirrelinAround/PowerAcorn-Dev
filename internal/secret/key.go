// Package secret opens purpose-specific keys for the automation account.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"io"
	"os"
	"syscall"
)

// The automation service holds the shared directory lock. A pending
// rotation disables only the affected store, leaving monitoring available.
func RotationPending(path string) bool {
	_, err := os.Lstat(path + ".next")
	return !os.IsNotExist(err)
}

func ActiveMaster(path string, owner uint32) ([]byte, error) {
	if RotationPending(path) {
		return nil, errors.New("master key rotation pending")
	}
	return ReadMaster(path, owner)
}

// ReadMaster also allows the offline rotation worker to open staged keys.
func ReadMaster(path string, owner uint32) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- Production uses a fixed root-owned path.
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0640 ||
		info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Sys().(*syscall.Stat_t).Uid != owner || info.Size() != 32 {
		return nil, errors.New("invalid master key file")
	}
	master, err := io.ReadAll(io.LimitReader(file, 33))
	if err != nil || len(master) != 32 {
		clear(master)
		return nil, errors.New("could not read master key")
	}
	return master, nil
}

func Cipher(master []byte) (cipher.AEAD, error) {
	if len(master) != 32 {
		return nil, errors.New("invalid master key length")
	}
	block, err := aes.NewCipher(master)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
