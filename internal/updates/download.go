package updates

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"poweracorn/packaging"
)

const downloadBase = "https://github.com/JustASquirrelinAround/PowerAcorn/releases/download/"

func verifyList(key string, sums, signature []byte) error {
	block, _ := pem.Decode([]byte(key))
	if block == nil {
		return errors.New("missing update key")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return err
	}
	signer, ok := pub.(*rsa.PublicKey)
	if !ok {
		return errors.New("invalid update key")
	}
	digest := sha256.Sum256(sums)
	return rsa.VerifyPKCS1v15(signer, crypto.SHA256, digest[:], signature)
}

// Stage downloads only the architecture selected by the installed executable.
// Never accept a key, installer location or filename from release notes.
func Stage(ctx context.Context, dir, tag, arch string) error {
	return stage(ctx, dir, tag, arch, packaging.PublicKey, nil)
}

func stage(ctx context.Context, dir, tag, arch, key string, transport http.RoundTripper) error {
	if !version.MatchString(tag) || (arch != "amd64" && arch != "arm64") {
		return errors.New("unsupported release or architecture")
	}
	client := http.Client{Transport: transport, Timeout: 3 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 4 || req.URL.Scheme != "https" || req.URL.Host != "release-assets.githubusercontent.com" || req.URL.User != nil {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	download := func(name string, limit int64) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadBase+tag+"/"+name, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("could not download %s from GitHub", name)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("could not download %s (HTTP %d)", name, resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil || len(data) == 0 || int64(len(data)) > limit {
			return nil, fmt.Errorf("invalid download for %s", name)
		}
		return data, nil
	}
	sums, err := download("SHA256SUMS", 64<<10)
	if err != nil {
		return err
	}
	sig, err := download("SHA256SUMS.sig", 4096)
	if err != nil {
		return err
	}
	if verifyList(key, sums, sig) != nil {
		return errors.New("release signature verification failed")
	}
	hashes := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(sums)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || len(fields[0]) != 64 || hashes[fields[1]] != "" {
			return errors.New("invalid signed checksum list")
		}
		hashes[fields[1]] = fields[0]
	}
	for _, name := range []string{"install-bundle.sh", "poweracorn-linux-" + arch + ".tar.gz"} {
		limit := int64(64 << 20)
		if name == "install-bundle.sh" {
			limit = 256 << 10
		}
		data, err := download(name, limit)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != hashes[name] {
			return fmt.Errorf("checksum verification failed for %s", name)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return err
		}
	}
	return nil
}
