// Package cacerts adds CA certificates to a JRE's truststore. Certificates come from service
// bindings of type ca-certificates (the type and layout Paketo uses: PEM files in the binding)
// and from SSL_CERT_FILE and SSL_CERT_DIR.
//
// Reading the certificate directory and the keystore formats is adapted from
// github.com/paketo-buildpacks/libjvm; see NOTICE.
package cacerts

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/buildpacks/libcnb/v2"
)

// BindingType is the service binding type whose files are PEM-encoded CA certificates.
const BindingType = "ca-certificates"

// Certificate is a CA certificate with the truststore alias it gets. The alias ends with the
// start of the certificate's SHA-256 fingerprint, so different certificates never share an alias,
// even when their sources' names run together (binding a-b, file ca.pem and binding a, file
// b-ca.pem) or differ only in case, which a JKS truststore ignores.
type Certificate struct {
	Alias string
	Block *pem.Block
}

// FromPEM returns the certificates in PEM data. source names the data in aliases and errors.
// Blocks other than CERTIFICATE are an error, so a private key put in a binding by mistake is
// never added to a truststore.
func FromPEM(source string, data []byte) ([]Certificate, error) {
	var out []Certificate
	for i := 0; ; i++ {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("%s contains a %s block; only CERTIFICATE blocks are allowed", source, block.Type)
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return nil, fmt.Errorf("%s contains an invalid certificate\n%w", source, err)
		}
		out = append(out, Certificate{Alias: fmt.Sprintf("%s-%d-%s", source, i, fingerprint(block.Bytes)), Block: block})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s contains no PEM-encoded certificate", source)
	}
	return out, nil
}

// FromBindings returns the certificates in every binding of type ca-certificates. Each file in
// such a binding, apart from type and provider, holds one or more certificates.
func FromBindings(bindings libcnb.Bindings) ([]Certificate, error) {
	var out []Certificate
	for _, b := range bindings {
		if !strings.EqualFold(b.Type, BindingType) {
			continue
		}
		keys := make([]string, 0, len(b.Secret))
		for k := range b.Secret {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) == 0 {
			return nil, fmt.Errorf("binding %s of type %s has no certificate files", b.Name, BindingType)
		}
		for _, k := range keys {
			certs, err := FromPEM(fmt.Sprintf("binding-%s-%s", b.Name, k), []byte(b.Secret[k]))
			if err != nil {
				return nil, err
			}
			out = append(out, certs...)
		}
	}
	return out, nil
}

// hashedName matches the OpenSSL c_rehash names (such as 5ad8a5d6.0) that SSL_CERT_DIR holds.
var hashedName = regexp.MustCompile(`^[[:xdigit:]]{8}\.[\d]$`)

// FromEnvironment returns the certificates in the file SSL_CERT_FILE names and in the
// directories SSL_CERT_DIR lists, as OpenSSL reads them. Unset variables add nothing.
func FromEnvironment(getenv func(string) string) ([]Certificate, error) {
	var out []Certificate
	if f := getenv("SSL_CERT_FILE"); f != "" {
		certs, err := fromFile(f)
		if err != nil {
			return nil, err
		}
		out = append(out, certs...)
	}
	for _, d := range filepath.SplitList(getenv("SSL_CERT_DIR")) {
		if d == "" {
			continue
		}
		entries, err := os.ReadDir(d)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("unable to list %s\n%w", d, err)
		}
		for _, e := range entries {
			if e.IsDir() || !hashedName.MatchString(e.Name()) {
				continue
			}
			certs, err := fromFile(filepath.Join(d, e.Name()))
			if err != nil {
				return nil, err
			}
			out = append(out, certs...)
		}
	}
	return out, nil
}

func fromFile(path string) ([]Certificate, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("unable to read %s\n%w", path, err)
	}
	return FromPEM(path, data)
}

// fingerprint returns the first 16 hex digits of a certificate's SHA-256 fingerprint.
func fingerprint(der []byte) string {
	s := sha256.Sum256(der)
	return hex.EncodeToString(s[:8])
}

// Digest identifies a set of certificates, so a layer that imported them can tell when they
// change. It doesn't depend on the order they were found in.
func Digest(certs []Certificate) string {
	sums := make([]string, len(certs))
	for i, c := range certs {
		s := sha256.Sum256(c.Block.Bytes)
		sums[i] = hex.EncodeToString(s[:])
	}
	sort.Strings(sums)
	all := sha256.Sum256([]byte(strings.Join(sums, "\n")))
	return hex.EncodeToString(all[:])
}

// Import adds certificates to the truststore at path, in place.
func Import(path string, certs []Certificate) error {
	ks, err := DetectKeystore(path)
	if err != nil {
		return fmt.Errorf("unable to open truststore %s\n%w", path, err)
	}
	for _, c := range certs {
		if err := ks.Add(c.Alias, c.Block); err != nil {
			return fmt.Errorf("unable to add %s to %s\n%w", c.Alias, path, err)
		}
	}
	if err := ks.Write(); err != nil {
		return fmt.Errorf("unable to write truststore %s\n%w", path, err)
	}
	return nil
}
