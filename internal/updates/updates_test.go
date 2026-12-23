package updates

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"testing"
)

func TestLatest(t *testing.T) {
	releases := []Release{{Tag: "v1.0.0"}, {Tag: "v1.1.0-preview.9", Preview: true}, {Tag: "v1.1.0-preview.22", Preview: true}, {Tag: "v2.0.0", Draft: true}, {Tag: "untrusted"}}
	for _, tc := range []struct {
		current, tag string
		newer        bool
	}{
		{"1.0.0+abcdef", "v1.0.0", false},
		{"1.1.0-preview.10+abcd", "v1.1.0-preview.22", true},
		{"1.1.0-preview.23", "v1.1.0-preview.22", false},
	} {
		tag := Latest(tc.current, releases).Tag
		if tag != tc.tag || Newer(tc.current, tag) != tc.newer {
			t.Errorf("%s: got %s", tc.current, tag)
		}
	}
	if !Newer("1.0.0-preview.99", "v1.0.0") || Newer("1.0.0", "v2.0.0-preview.1") {
		t.Fatal("stable release ordering")
	}
}

type assets map[string][]byte

func (a assets) RoundTrip(r *http.Request) (*http.Response, error) {
	name := path.Base(r.URL.Path)
	if r.URL.String() != downloadBase+"v1.0.0/"+name || r.Header.Get("Authorization") != "" {
		return nil, fmt.Errorf("unexpected request")
	}
	if a[name] == nil {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.invalid/"}}, Body: http.NoBody}, nil
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(a[name]))}, nil
}

func TestSignedStage(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pub := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	a := assets{"install-bundle.sh": []byte("installer"), "poweracorn-linux-arm64.tar.gz": []byte("bundle")}
	var sums bytes.Buffer
	for n, b := range a {
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b), n)
	}
	a["SHA256SUMS"] = sums.Bytes()
	h := sha256.Sum256(sums.Bytes())
	a["SHA256SUMS.sig"], err = rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = stage(t.Context(), dir, "v1.0.0", "arm64", pub, a); err != nil {
		t.Fatal(err)
	}
	for n, b := range a {
		file, err := os.ReadFile(filepath.Join(dir, n))
		if n == "SHA256SUMS" || n == "SHA256SUMS.sig" {
			if !os.IsNotExist(err) {
				t.Fatal(n)
			}
			continue
		}
		if err != nil || !bytes.Equal(file, b) {
			t.Fatal(n, err)
		}
		a[n] = []byte("modified")
		if stage(t.Context(), t.TempDir(), "v1.0.0", "arm64", pub, a) == nil {
			t.Fatal("accepted tampered file", n)
		}
		a[n] = b
	}
	for _, name := range []string{"SHA256SUMS", "SHA256SUMS.sig"} {
		b := a[name]
		a[name] = []byte("modified")
		if stage(t.Context(), t.TempDir(), "v1.0.0", "arm64", pub, a) == nil {
			t.Fatal("accepted tampered metadata", name)
		}
		a[name] = b
	}
	for _, tc := range [][2]string{{"v1.0.0", "amd64"}, {"v1.0.0", "other"}, {"../v1.0.0", "arm64"}} {
		if stage(t.Context(), t.TempDir(), tc[0], tc[1], pub, a) == nil {
			t.Fatal("accepted missing, redirected or unsafe asset", tc)
		}
	}
}
