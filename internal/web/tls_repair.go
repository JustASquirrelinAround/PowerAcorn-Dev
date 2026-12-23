package web

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"poweracorn/internal/tempfiles"
	"slices"
	"syscall"
	"time"
)

// ConfigureWebCertificate updates the names and addresses on the installed identity.
func ConfigureWebCertificate(dir string, addresses []net.IP) (bool, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return false, err
	}
	return configureCertificate(dir, addresses, machineName(hostname))
}

func configureCertificate(dir string, addresses []net.IP, hostname string) (bool, error) {
	names := []string{"localhost"}
	if hostname != "" {
		names = append(names, hostname)
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !safeIdentityEntry(info) {
		return false, errors.New("unsafe certificate directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer root.Close()

	tempfiles.Sweep(dir, ".localhost-repair-")
	const name = "localhost.crt"
	for _, entry := range []string{name, "localhost.key"} {
		info, err := root.Lstat(entry)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 || !safeIdentityEntry(info) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
			return false, errors.New("unsafe certificate file")
		}
	}
	public, err := root.ReadFile(name)
	if err != nil {
		return false, err
	}
	block, rest := pem.Decode(public)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 || block.Type != "CERTIFICATE" {
		return false, errors.New("invalid localhost certificate")
	}
	old, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false, err
	}
	if old.Subject.CommonName == "localhost" && old.Issuer.CommonName == "localhost" && managedDNSNames(old) && slices.Equal(names, old.DNSNames) &&
		len(old.IPAddresses) == len(addresses) && sameAddresses(old.IPAddresses, addresses) &&
		time.Until(old.NotAfter) > 30*24*time.Hour {
		return false, nil
	}
	if old.IsCA || (old.Subject.CommonName != "" && old.Subject.CommonName != "localhost") ||
		!managedDNSNames(old) || len(old.EmailAddresses)+len(old.URIs) != 0 ||
		!bytes.Equal(old.RawSubject, old.RawIssuer) || old.VerifyHostname("localhost") != nil ||
		old.CheckSignature(old.SignatureAlgorithm, old.RawTBSCertificate, old.Signature) != nil {
		return false, errors.New("certificate does not match the installed PowerAcorn identity")
	}
	private, err := root.ReadFile("localhost.key")
	if err != nil {
		return false, err
	}
	pair, err := tls.X509KeyPair(public, private)
	if err != nil {
		return false, err
	}
	key, ok := pair.PrivateKey.(*ecdsa.PrivateKey)
	if !ok {
		return false, errors.New("unexpected localhost key type")
	}
	replacement, _, err := identityWithKey(key, 365*24*time.Hour, addresses, hostname)
	if err != nil {
		return false, err
	}

	file, err := os.CreateTemp(dir, ".localhost-repair-*")
	if err != nil {
		return false, err
	}
	tmp := filepath.Base(file.Name())
	defer func() { _ = root.Remove(tmp) }()
	// This is the public certificate. The private directory and existing key retain their permissions.
	writeErr := pem.Encode(file, &pem.Block{Type: "CERTIFICATE", Bytes: replacement.Certificate[0]})
	if err := errors.Join(writeErr, file.Chmod(0644), file.Sync(), file.Close()); err != nil {
		return false, err
	}
	if err := root.Rename(tmp, name); err != nil {
		return false, err
	}
	dirFile, err := root.Open(".")
	if err != nil {
		return false, err
	}
	return true, errors.Join(dirFile.Sync(), dirFile.Close())
}

func safeIdentityEntry(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.Mode().Perm()&0022 == 0
}

func sameAddresses(previous, current []net.IP) bool {
	for i, ip := range current {
		if !previous[i].Equal(ip) {
			return false
		}
	}
	return true
}

// RenewableTLS keeps serving the last working identity on read or validation
// failure. The installer owns key rotation. Only a same-key renewal is live.
func (s *Server) RenewableTLS(ctx context.Context, dir string, cert tls.Certificate) *tls.Config {
	return s.renewableTLS(ctx, dir, cert, time.Minute)
}

func (s *Server) renewableTLS(ctx context.Context, dir string, cert tls.Certificate, interval time.Duration) *tls.Config {
	current := &cert
	config := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		s.identityMu.RLock()
		defer s.identityMu.RUnlock()
		return current, nil
	}}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		failed := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				next, err := renewedIdentity(dir, current)
				if err != nil {
					if !failed {
						log.Print("could not reload HTTPS certificate, retaining the previous identity")
					}
					failed = true
					continue
				}
				failed = false
				if next != nil {
					s.identityMu.Lock()
					current = next
					s.allowedHosts = certificateHosts(next.Leaf)
					s.certificateExpires = next.Leaf.NotAfter.UTC()
					s.identityMu.Unlock()
					log.Printf("Updated HTTPS certificate SHA-256 %X", sha256.Sum256(next.Certificate[0]))
				}
			}
		}
	}()
	return config
}

func renewedIdentity(dir string, current *tls.Certificate) (*tls.Certificate, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	public, err := root.ReadFile("localhost.crt")
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(public)
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("invalid certificate file")
	}
	if bytes.Equal(block.Bytes, current.Certificate[0]) {
		return nil, nil
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := current.PrivateKey.(*ecdsa.PrivateKey)
	now := time.Now()
	if !ok || !key.PublicKey.Equal(leaf.PublicKey) || now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) ||
		leaf.IsCA || !managedDNSNames(leaf) || leaf.Subject.CommonName != "localhost" || leaf.VerifyHostname("localhost") != nil ||
		leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
		return nil, errors.New("invalid renewal")
	}
	return &tls.Certificate{Certificate: [][]byte{block.Bytes}, Leaf: leaf, PrivateKey: key}, nil
}
