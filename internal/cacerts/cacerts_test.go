package cacerts_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/buildpacks/libcnb/v2"
	"github.com/pavlo-v-chernykh/keystore-go/v4"
	"software.sslmate.com/src/go-pkcs12"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/cacerts"
)

// newCA returns a throwaway self-signed CA certificate, PEM-encoded.
func newCA(t *testing.T, name string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestFromPEM(t *testing.T) {
	data := append(newCA(t, "one"), newCA(t, "two")...)
	certs, err := cacerts.FromPEM("corp.pem", data)
	if err != nil {
		t.Fatal(err)
	}
	if len(certs) != 2 || !strings.HasPrefix(certs[0].Alias, "corp.pem-0-") || !strings.HasPrefix(certs[1].Alias, "corp.pem-1-") {
		t.Errorf("got %+v", certs)
	}
}

func TestFromPEMRejects(t *testing.T) {
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("x")})
	bad := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("not DER")})
	for name, data := range map[string][]byte{
		"private key":   append(newCA(t, "ok"), key...),
		"invalid DER":   bad,
		"no PEM at all": []byte("hello"),
	} {
		if _, err := cacerts.FromPEM("x.pem", data); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestFromBindings(t *testing.T) {
	bindings := libcnb.Bindings{
		libcnb.NewBinding("corp", "/bindings/corp", map[string]string{
			"type": "ca-certificates", "b.pem": string(newCA(t, "b")), "a.pem": string(newCA(t, "a")),
		}),
		libcnb.NewBinding("settings", "/bindings/settings", map[string]string{
			"type": "ballerina-settings", "Settings.toml": "x",
		}),
	}
	certs, err := cacerts.FromBindings(bindings)
	if err != nil {
		t.Fatal(err)
	}
	if len(certs) != 2 || !strings.HasPrefix(certs[0].Alias, "binding-corp-a.pem-0-") || !strings.HasPrefix(certs[1].Alias, "binding-corp-b.pem-0-") {
		t.Errorf("got %+v", certs)
	}

	empty := libcnb.Bindings{libcnb.NewBinding("e", "/bindings/e", map[string]string{"type": "ca-certificates"})}
	if _, err := cacerts.FromBindings(empty); err == nil {
		t.Error("expected an error for a binding with no files")
	}
}

func TestFromEnvironment(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bundle.pem")
	certDir := filepath.Join(dir, "certs")
	if err := os.MkdirAll(certDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		file:                                     newCA(t, "bundle"),
		filepath.Join(certDir, "5ad8a5d6.0"):     newCA(t, "hashed"),
		filepath.Join(certDir, "not-hashed.pem"): []byte("ignored, so never parsed"),
	} {
		if err := os.WriteFile(name, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{"SSL_CERT_FILE": file, "SSL_CERT_DIR": certDir + string(filepath.ListSeparator) + filepath.Join(dir, "missing")}
	certs, err := cacerts.FromEnvironment(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if len(certs) != 2 {
		t.Errorf("got %d certificates", len(certs))
	}

	if certs, err := cacerts.FromEnvironment(func(string) string { return "" }); err != nil || len(certs) != 0 {
		t.Errorf("unset variables: %d, %v", len(certs), err)
	}
}

func TestDigest(t *testing.T) {
	a, _ := cacerts.FromPEM("a", newCA(t, "a"))
	b, _ := cacerts.FromPEM("b", newCA(t, "b"))
	ab := cacerts.Digest(append(append([]cacerts.Certificate{}, a...), b...))
	ba := cacerts.Digest(append(append([]cacerts.Certificate{}, b...), a...))
	if ab != ba {
		t.Error("digest depends on order")
	}
	if ab == cacerts.Digest(a) {
		t.Error("digest ignores a certificate")
	}
}

func TestImportJKS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cacerts")
	ks := keystore.New()
	existing, _ := cacerts.FromPEM("existing", newCA(t, "existing"))
	if err := ks.SetTrustedCertificateEntry("existing", keystore.TrustedCertificateEntry{
		CreationTime: time.Now(),
		Certificate:  keystore.Certificate{Type: "X.509", Content: existing[0].Block.Bytes},
	}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := ks.Store(f, []byte("changeit")); err != nil {
		t.Fatal(err)
	}
	f.Close()

	certs, _ := cacerts.FromPEM("corp", newCA(t, "corp"))
	if err := cacerts.Import(path, certs); err != nil {
		t.Fatal(err)
	}

	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	got := keystore.New(keystore.WithOrderedAliases())
	if err := got.Load(in, []byte("changeit")); err != nil {
		t.Fatal(err)
	}
	if aliases := strings.Join(got.Aliases(), ","); aliases != certs[0].Alias+",existing" {
		t.Errorf("aliases %s", aliases)
	}
}

func TestImportPKCS12(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cacerts")
	existing, _ := cacerts.FromPEM("existing", newCA(t, "existing"))
	cert, _ := x509.ParseCertificate(existing[0].Block.Bytes)
	data, err := pkcs12.Passwordless.EncodeTrustStoreEntries([]pkcs12.TrustStoreEntry{{Cert: cert, FriendlyName: "existing"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	certs, _ := cacerts.FromPEM("corp", newCA(t, "corp"))
	if err := cacerts.Import(path, certs); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pkcs12.DecodeTrustStore(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Subject.CommonName != "corp" {
		t.Errorf("got %d certificates", len(got))
	}
}

// Names that run together, or differ only in case, still give different certificates different
// aliases, so a JKS import doesn't replace one with the other.
func TestAliasesDontCollide(t *testing.T) {
	a, _ := cacerts.FromPEM("binding-a-b-ca.pem", newCA(t, "one"))
	b, _ := cacerts.FromPEM("binding-a-b-ca.pem", newCA(t, "two"))
	c, _ := cacerts.FromPEM("BINDING-A-B-CA.pem", newCA(t, "three"))
	if a[0].Alias == b[0].Alias || strings.EqualFold(a[0].Alias, c[0].Alias) {
		t.Errorf("aliases collide: %s, %s, %s", a[0].Alias, b[0].Alias, c[0].Alias)
	}
	again, _ := cacerts.FromPEM("binding-a-b-ca.pem", pem.EncodeToMemory(a[0].Block))
	if again[0].Alias != a[0].Alias {
		t.Errorf("alias changed for the same certificate: %s, %s", a[0].Alias, again[0].Alias)
	}

	path := filepath.Join(t.TempDir(), "cacerts")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := keystore.New().Store(f, []byte("changeit")); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := cacerts.Import(path, append(append(a, b...), c...)); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	got := keystore.New()
	if err := got.Load(in, []byte("changeit")); err != nil {
		t.Fatal(err)
	}
	if n := len(got.Aliases()); n != 3 {
		t.Errorf("truststore has %d entries, want 3", n)
	}
}

func TestImportRejectsMissingTruststore(t *testing.T) {
	certs, _ := cacerts.FromPEM("corp", newCA(t, "corp"))
	if err := cacerts.Import(filepath.Join(t.TempDir(), "missing"), certs); err == nil {
		t.Error("expected an error")
	}
}
