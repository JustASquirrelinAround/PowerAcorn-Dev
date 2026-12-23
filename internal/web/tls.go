package web

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"regexp"
	"strings"
	"time"
)

// Temporary identity for the local simulator. The operator verifies its fingerprint.
func Identity() (tls.Certificate, string, error) {
	return identity(24 * time.Hour)
}

func identity(validity time.Duration) (tls.Certificate, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	return identityWithKey(key, validity, []net.IP{net.IPv4(127, 0, 0, 1)})
}

const managedUnit = "PowerAcorn managed HTTPS"

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Allow one exact machine name, never a wildcard or a supplied Host header.
func machineName(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if len(host) > 253 || host == "localhost" || strings.Trim(host, "0123456789.") == "" {
		return ""
	}
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return ""
		}
	}
	return host
}

func managedDNSNames(leaf *x509.Certificate) bool {
	if len(leaf.DNSNames) == 0 || leaf.DNSNames[0] != "localhost" {
		return false
	}
	if len(leaf.DNSNames) == 1 {
		return true
	}
	return len(leaf.DNSNames) == 2 && len(leaf.Subject.OrganizationalUnit) == 1 && leaf.Subject.OrganizationalUnit[0] == managedUnit &&
		leaf.DNSNames[1] != "" && machineName(leaf.DNSNames[1]) == leaf.DNSNames[1]
}

func identityWithKey(key *ecdsa.PrivateKey, validity time.Duration, addresses []net.IP, hostname ...string) (tls.Certificate, string, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, "", err
	}
	now := time.Now()
	cert := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(validity),
		DNSNames:     []string{"localhost"},
		IPAddresses:  addresses,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if len(hostname) == 1 && machineName(hostname[0]) != "" {
		cert.Subject.OrganizationalUnit = []string{managedUnit}
		cert.DNSNames = append(cert.DNSNames, machineName(hostname[0]))
	}
	der, err := x509.CreateCertificate(rand.Reader, &cert, &cert, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, fmt.Sprintf("%X", sha256.Sum256(der)), nil
}
