package cacerts

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"software.sslmate.com/src/go-pkcs12"
)

// Java keys PKCS12 entries by name, so two certificates with the same subject need different
// names to both stay trusted.
func TestPKCS12SameSubjectGetsDistinctNames(t *testing.T) {
	same1, same2 := testCert(t, 1, "same"), testCert(t, 2, "same")
	// A third certificate whose subject already reads like the name same2 would get.
	lookalike := testCert(t, 3, "same ("+fingerprint(same2.Raw)+")")

	ks := pkcs12Store(t, same1, lookalike, same2)
	seen := map[string]bool{}
	for _, e := range ks.entries {
		if seen[e.FriendlyName] {
			t.Errorf("name %q is used twice", e.FriendlyName)
		}
		seen[e.FriendlyName] = true
	}
	if len(ks.entries) != 3 {
		t.Errorf("got %d entries, want 3", len(ks.entries))
	}
}

func testCert(t *testing.T, serial int64, cn string) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func pkcs12Store(t *testing.T, certs ...*x509.Certificate) *PasswordLessPKCS12Keystore {
	t.Helper()
	data, err := pkcs12.Passwordless.EncodeTrustStore(certs, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cacerts")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	ks, err := NewPasswordLessPKCS12Keystore(path)
	if err != nil {
		t.Fatal(err)
	}
	return ks
}
