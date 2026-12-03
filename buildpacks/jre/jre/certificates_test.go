package jre_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"
	"software.sslmate.com/src/go-pkcs12"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/jre/jre"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/cacerts"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/sbom"
)

func throwawayCA(t *testing.T, name string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// javaHome makes a JAVA_HOME whose truststore holds one certificate, like a JRE's cacerts.
func javaHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	block, _ := pem.Decode(throwawayCA(t, "public root"))
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	data, err := pkcs12.Passwordless.EncodeTrustStoreEntries([]pkcs12.TrustStoreEntry{{Cert: cert, FriendlyName: "root"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	path := jre.TruststorePath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

func truststoreSize(t *testing.T, path string) int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	certs, err := pkcs12.DecodeTrustStore(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	return len(certs)
}

// bindingRoot writes a ca-certificates binding and returns the binding root.
func bindingRoot(t *testing.T, certs ...[]byte) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "corp-ca")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "type"), []byte("ca-certificates\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i, c := range certs {
		if err := os.WriteFile(filepath.Join(dir, string(rune('a'+i))+".pem"), c, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestNewJRELayerMetadataTracksCertificates(t *testing.T) {
	dep := libpak.BuildModuleDependency{ID: "jre", Name: "Eclipse Temurin JRE", Version: "21.0.9+10", Checksum: "sha256:abc"}
	logger := log.NewPaketoLogger(&bytes.Buffer{})

	plain := jre.NewJRE(dep, libpak.DependencyCache{}, libcnb.LayerTypes{Launch: true}, nil, sbom.Tool{}, logger)
	if !reflect.DeepEqual(plain.LayerContributor.ExpectedMetadata, dep.GetMetadata()) {
		t.Errorf("without certificates the metadata should stay the dependency's, got %+v", plain.LayerContributor.ExpectedMetadata)
	}

	a, _ := cacerts.FromPEM("a", throwawayCA(t, "a"))
	b, _ := cacerts.FromPEM("b", throwawayCA(t, "b"))
	withA := jre.NewJRE(dep, libpak.DependencyCache{}, libcnb.LayerTypes{Launch: true}, a, sbom.Tool{}, logger).LayerContributor.ExpectedMetadata
	withB := jre.NewJRE(dep, libpak.DependencyCache{}, libcnb.LayerTypes{Launch: true}, b, sbom.Tool{}, logger).LayerContributor.ExpectedMetadata
	if reflect.DeepEqual(withA, withB) {
		t.Error("different certificates give the same layer metadata")
	}
	if withA.(map[string]interface{})["version"] != "21.0.9+10" {
		t.Errorf("metadata lost the dependency: %+v", withA)
	}
}

func TestHelperLayer(t *testing.T) {
	bp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bp, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bp, "bin", "helper"), []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	layers := libcnb.Layers{Path: t.TempDir()}
	layer, err := layers.Layer("helper")
	if err != nil {
		t.Fatal(err)
	}

	if err := jre.NewHelper(bp, log.NewPaketoLogger(&bytes.Buffer{})).Contribute(&layer); err != nil {
		t.Fatal(err)
	}
	if !layer.LayerTypes.Launch || layer.LayerTypes.Build || layer.LayerTypes.Cache {
		t.Errorf("layer types %+v", layer.LayerTypes)
	}
	target, err := os.Readlink(filepath.Join(layer.Path, "exec.d", "ca-certificates"))
	if err != nil || target != filepath.Join("..", "bin", "helper") {
		t.Errorf("exec.d link %q, %v", target, err)
	}
	if got, _ := os.ReadFile(filepath.Join(layer.Path, "exec.d", "ca-certificates")); string(got) != "binary" {
		t.Errorf("exec.d link resolves to %q", got)
	}
}

func TestRuntimeCertificatesWithoutBindings(t *testing.T) {
	home := javaHome(t)
	env := map[string]string{"JAVA_HOME": home, "SERVICE_BINDING_ROOT": t.TempDir()}
	got, err := jre.RuntimeCertificates{Getenv: func(k string) string { return env[k] }, TempDir: t.TempDir(), Out: &bytes.Buffer{}}.Execute()
	if err != nil || got != nil {
		t.Fatalf("got %v, %v", got, err)
	}
	if n := truststoreSize(t, jre.TruststorePath(home)); n != 1 {
		t.Errorf("truststore changed: %d certificates", n)
	}
}

func TestRuntimeCertificatesLeavesWritableTruststoreAlone(t *testing.T) {
	home := javaHome(t)
	tmp := t.TempDir()
	env := map[string]string{"JAVA_HOME": home, "SERVICE_BINDING_ROOT": bindingRoot(t, throwawayCA(t, "corp"))}
	got, err := jre.RuntimeCertificates{Getenv: func(k string) string { return env[k] }, TempDir: tmp, Out: &bytes.Buffer{}}.Execute()
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(tmp, "ballerina-truststore")
	if want := "-Djavax.net.ssl.trustStore=" + copied; got["JAVA_TOOL_OPTIONS"] != want {
		t.Errorf("JAVA_TOOL_OPTIONS = %q, want %q", got["JAVA_TOOL_OPTIONS"], want)
	}
	if n := truststoreSize(t, copied); n != 2 {
		t.Errorf("copied truststore has %d certificates, want 2", n)
	}
	if n := truststoreSize(t, jre.TruststorePath(home)); n != 1 {
		t.Errorf("image truststore has %d certificates, want 1", n)
	}
}

func TestRuntimeCertificatesReadOnlyTruststore(t *testing.T) {
	home := javaHome(t)
	if err := os.Chmod(jre.TruststorePath(home), 0o444); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	env := map[string]string{
		"JAVA_HOME":            home,
		"SERVICE_BINDING_ROOT": bindingRoot(t, throwawayCA(t, "corp"), throwawayCA(t, "proxy")),
		"JAVA_TOOL_OPTIONS":    "-Xss1m",
	}
	out := &bytes.Buffer{}
	got, err := jre.RuntimeCertificates{Getenv: func(k string) string { return env[k] }, TempDir: tmp, Out: out}.Execute()
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(tmp, "ballerina-truststore")
	if want := "-Xss1m -Djavax.net.ssl.trustStore=" + copied; got["JAVA_TOOL_OPTIONS"] != want {
		t.Errorf("JAVA_TOOL_OPTIONS = %q, want %q", got["JAVA_TOOL_OPTIONS"], want)
	}
	if n := truststoreSize(t, copied); n != 3 {
		t.Errorf("copied truststore has %d certificates, want 3", n)
	}
	if n := truststoreSize(t, jre.TruststorePath(home)); n != 1 {
		t.Errorf("image truststore changed: %d certificates", n)
	}
	if !strings.Contains(out.String(), "Added 2 CA certificate(s)") {
		t.Errorf("output %q", out)
	}
}

func TestRuntimeCertificatesRejectsBadBinding(t *testing.T) {
	env := map[string]string{"JAVA_HOME": javaHome(t), "SERVICE_BINDING_ROOT": bindingRoot(t, []byte("not a certificate"))}
	if _, err := (jre.RuntimeCertificates{Getenv: func(k string) string { return env[k] }, TempDir: t.TempDir(), Out: &bytes.Buffer{}}).Execute(); err == nil {
		t.Error("expected an error")
	}
}
