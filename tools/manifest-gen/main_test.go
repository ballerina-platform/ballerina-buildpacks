package main

import (
	"strings"
	"testing"

	"github.com/Masterminds/semver/v3"
)

func TestAdoptiumVersions(t *testing.T) {
	for _, tc := range []struct {
		name               string
		in                 adoptiumVersion
		version, purl, cpe string
	}{
		{"three parts", adoptiumVersion{Major: 21, Security: 9, Build: 10, OpenJDKVersion: "21.0.9+10", Semver: "21.0.9+10"},
			"21.0.9+10", "21.0.9+10", "21.0.9"},
		{"four parts", adoptiumVersion{Major: 11, Security: 33, Patch: 1, Build: 1, OpenJDKVersion: "11.0.33.1+1", Semver: "11.0.33+100000001"},
			"11.0.33+100000001", "11.0.33.1+1", "11.0.33.1"},
		{"no semver field, three parts", adoptiumVersion{Major: 17, Security: 17, Build: 10},
			"17.0.17+10", "17.0.17+10", "17.0.17"},
		{"LTS tag", adoptiumVersion{Major: 21, Security: 13, Patch: 1, Build: 2, OpenJDKVersion: "21.0.13.1+2-LTS", Semver: "21.0.13+100000002.0.LTS"},
			"21.0.13+100000002", "21.0.13.1+2", "21.0.13.1"},
		{"no semver field, four parts", adoptiumVersion{Major: 25, Security: 5, Patch: 1, Build: 2},
			"25.0.5+100000002", "25.0.5.1+2", "25.0.5.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			version, purl, cpe, err := tc.in.versions()
			if err != nil {
				t.Fatal(err)
			}
			if version != tc.version || purl != tc.purl || cpe != tc.cpe {
				t.Errorf("got %q, %q, %q", version, purl, cpe)
			}
		})
	}
}

// libpak parses every entry's version and matches it against the constraint the JRE buildpack
// asks for, such as "11.*".
func TestAdoptiumVersionsMatchFeatureConstraint(t *testing.T) {
	version, _, _, err := adoptiumVersion{Major: 11, Security: 33, Patch: 1, Build: 1, OpenJDKVersion: "11.0.33.1+1", Semver: "11.0.33+100000001"}.versions()
	if err != nil {
		t.Fatal(err)
	}
	v, err := semver.NewVersion(version)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := semver.NewConstraint("11.*"); !c.Check(v) {
		t.Errorf("%s does not match 11.*", version)
	}
	if c, _ := semver.NewConstraint("17.*"); c.Check(v) {
		t.Errorf("%s matches 17.*", version)
	}
}

func TestAdoptiumVersionsRejectsInconsistentData(t *testing.T) {
	for name, in := range map[string]adoptiumVersion{
		"openjdk version differs":      {Major: 11, Security: 33, Build: 1, OpenJDKVersion: "11.0.34+1", Semver: "11.0.33+1"},
		"semver differs":               {Major: 11, Security: 33, Build: 1, OpenJDKVersion: "11.0.33+1", Semver: "11.0.32+1"},
		"semver encodes another patch": {Major: 11, Security: 33, Patch: 1, Build: 1, OpenJDKVersion: "11.0.33.1+1", Semver: "11.0.33+200000001"},
	} {
		if _, _, _, err := in.versions(); err == nil || !strings.Contains(err.Error(), "Adoptium") {
			t.Errorf("%s: expected an error, got %v", name, err)
		}
	}
}

func TestJRESectionUsesOpenJDKVersionInPURL(t *testing.T) {
	got := jreSection([]jre{{kind: jreImage, version: "11.0.33+100000001", purlVersion: "11.0.33.1+1", cpeVersion: "11.0.33.1", uri: "https://example/jre.tar.gz", sha256: "abc", arch: "arm64"}})
	for _, want := range []string{
		`version = "11.0.33+100000001"`,
		`purls = ["pkg:generic/eclipse-temurin-jre@11.0.33.1%2B1?arch=arm64"]`,
		`cpes = ["cpe:2.3:a:eclipse:temurin:11.0.33.1:*:*:*:*:*:*:*"]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %s:\n%s", want, got)
		}
	}
}

func TestJRESectionWritesJREsAndJDKs(t *testing.T) {
	got := jreSection([]jre{
		{kind: jreImage, version: "21.0.9+10", purlVersion: "21.0.9+10", cpeVersion: "21.0.9", uri: "https://example/jre.tar.gz", sha256: "abc", arch: "amd64"},
		{kind: jdkImage, version: "21.0.9+10", purlVersion: "21.0.9+10", cpeVersion: "21.0.9", uri: "https://example/jdk.tar.gz", sha256: "def", arch: "arm64"},
	})
	for _, want := range []string{
		"id = \"jre\"\n  name = \"Eclipse Temurin JRE\"",
		`purls = ["pkg:generic/eclipse-temurin-jre@21.0.9%2B10?arch=amd64"]`,
		"id = \"jdk\"\n  name = \"Eclipse Temurin JDK\"",
		`purls = ["pkg:generic/eclipse-temurin-jdk@21.0.9%2B10?arch=arm64"]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %s:\n%s", want, got)
		}
	}
}
