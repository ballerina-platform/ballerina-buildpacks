/*
 * Copyright 2018-2020 the original author or authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// Adapted from github.com/paketo-buildpacks/libjvm v1.46.0, keystore.go. Changes: Write fails
// instead of silently skipping a truststore it can't write, Len is gone, and PKCS12 entries
// with the same subject get distinct names. See NOTICE.

package cacerts

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/pavlo-v-chernykh/keystore-go/v4"
	"software.sslmate.com/src/go-pkcs12"
)

// normalizedTime is the creation time of added entries, so the same certificates give the same
// truststore bytes.
var normalizedTime = time.Date(1980, time.January, 1, 0, 0, 1, 0, time.UTC)

// Keystore is a Java truststore that certificates can be added to.
type Keystore interface {
	Add(alias string, b *pem.Block) error
	Write() error
}

// DetectKeystore opens a JRE truststore: JKS (Java 11 and 17 ship cacerts in this format) or
// password-less PKCS12 (later releases).
func DetectKeystore(location string) (Keystore, error) {
	buf, err := os.ReadFile(location)
	if err != nil {
		return nil, err
	}
	if len(buf) == 0 {
		return nil, errors.New("empty keystore found")
	}
	if len(buf) > 3 && buf[0] == 0xFE && buf[1] == 0xED && buf[2] == 0xFE && buf[3] == 0xED {
		return NewJKSKeystore(location, "changeit")
	}
	return NewPasswordLessPKCS12Keystore(location)
}

var _ Keystore = &JKSKeystore{}

// JKSKeystore is a truststore in Java's JKS format.
type JKSKeystore struct {
	location string
	password string
	store    keystore.KeyStore
}

func NewJKSKeystore(location, password string) (*JKSKeystore, error) {
	in, err := os.Open(location)
	if err != nil {
		return nil, fmt.Errorf("unable to open %s\n%w", location, err)
	}
	defer in.Close()

	ks := keystore.New(keystore.WithOrderedAliases())
	if err := ks.Load(in, []byte(password)); err != nil {
		return nil, fmt.Errorf("unable to decode keystore\n%w", err)
	}
	return &JKSKeystore{location: location, password: password, store: ks}, nil
}

func (k *JKSKeystore) Add(alias string, b *pem.Block) error {
	entry := keystore.TrustedCertificateEntry{
		CreationTime: normalizedTime,
		Certificate:  keystore.Certificate{Type: "X.509", Content: b.Bytes},
	}
	if err := k.store.SetTrustedCertificateEntry(alias, entry); err != nil {
		return fmt.Errorf("unable to add trusted entry\n%w", err)
	}
	return nil
}

func (k *JKSKeystore) Write() error {
	out, err := os.OpenFile(k.location, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("unable to open %s\n%w", k.location, err)
	}
	defer out.Close()
	if err := k.store.Store(out, []byte(k.password)); err != nil {
		return fmt.Errorf("unable to encode keystore\n%w", err)
	}
	return nil
}

var _ Keystore = &PasswordLessPKCS12Keystore{}

// PasswordLessPKCS12Keystore is a PKCS12 truststore without a password.
type PasswordLessPKCS12Keystore struct {
	location string
	entries  []pkcs12.TrustStoreEntry
}

func NewPasswordLessPKCS12Keystore(location string) (*PasswordLessPKCS12Keystore, error) {
	in, err := os.ReadFile(location)
	if err != nil {
		return nil, err
	}
	certs, err := pkcs12.DecodeTrustStore(in, "")
	if err != nil {
		return nil, err
	}
	// DecodeTrustStore drops the aliases, so each entry is named after its subject. Java keys
	// entries by name, so a subject that is already taken gets the certificate's fingerprint too,
	// and a number if another certificate's subject already reads that way.
	var entries []pkcs12.TrustStoreEntry
	taken := map[string]bool{}
	for _, c := range certs {
		subject := c.Subject.String()
		name := subject
		if taken[strings.ToLower(name)] {
			name = fmt.Sprintf("%s (%s)", subject, fingerprint(c.Raw))
		}
		for n := 2; taken[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s (%s %d)", subject, fingerprint(c.Raw), n)
		}
		taken[strings.ToLower(name)] = true
		entries = append(entries, pkcs12.TrustStoreEntry{Cert: c, FriendlyName: name})
	}
	return &PasswordLessPKCS12Keystore{location: location, entries: entries}, nil
}

func (k *PasswordLessPKCS12Keystore) Add(alias string, b *pem.Block) error {
	cert, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		return err
	}
	k.entries = append(k.entries, pkcs12.TrustStoreEntry{Cert: cert, FriendlyName: alias})
	return nil
}

func (k *PasswordLessPKCS12Keystore) Write() error {
	data, err := pkcs12.Passwordless.EncodeTrustStoreEntries(k.entries, "")
	if err != nil {
		return err
	}
	return os.WriteFile(k.location, data, 0o644)
}
