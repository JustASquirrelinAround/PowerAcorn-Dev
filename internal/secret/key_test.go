package secret

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestMasterKeyFileAndRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master")
	uid := uint32(os.Getuid())
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	write := func(size int, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, bytes.Repeat([]byte{1}, size), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	reject := func(name string, owner uint32) {
		t.Helper()
		if value, err := ActiveMaster(name, owner); err == nil || value != nil {
			t.Fatal("accepted invalid key file")
		}
	}
	reject(path, uid)
	for _, size := range []int{0, 31, 33} {
		write(size, 0640)
		reject(path, uid)
	}
	write(32, 0600)
	reject(path, uid)
	write(32, 0640)
	if err := os.WriteFile(path, key, 0640); err != nil {
		t.Fatal(err)
	}
	reject(path, uid+1)
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	reject(path+".link", uid)
	if err := os.Link(path, path+".hard"); err != nil {
		t.Fatal(err)
	}
	reject(path, uid)
	if err := os.Remove(path + ".hard"); err != nil {
		t.Fatal(err)
	}
	if value, err := ActiveMaster(path, uid); err != nil || !bytes.Equal(value, key) {
		t.Fatal("could not open valid key", err)
	}
	if err := os.WriteFile(path+".next", key, 0600); err != nil {
		t.Fatal(err)
	}
	if !RotationPending(path) {
		t.Fatal("pending rotation missed")
	}
	reject(path, uid)
	if _, err := ReadMaster(path, uid); err != nil {
		t.Fatal(err)
	}
}

func TestSecretRoundTripAndBinding(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	if _, err := Cipher(key[:16]); err == nil {
		t.Fatal("accepted short key")
	}
	seal, err := Cipher(key)
	if err != nil {
		t.Fatal(err)
	}
	data, aad := []byte("fixture"), []byte("account A")
	sealed := seal.Seal(nil, nil, data, aad)
	if bytes.Equal(sealed, seal.Seal(nil, nil, data, aad)) {
		t.Fatal("expected independently randomized records")
	}
	if got, err := seal.Open(nil, nil, sealed, aad); err != nil || !bytes.Equal(got, data) {
		t.Fatal("round trip failed")
	}
	if _, err := seal.Open(nil, nil, sealed, []byte("account B")); err == nil {
		t.Fatal("accepted another account")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := seal.Open(nil, nil, sealed, aad); err == nil {
		t.Fatal("accepted modified record")
	}
}
