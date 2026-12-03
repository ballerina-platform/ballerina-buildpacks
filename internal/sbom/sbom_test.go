package sbom_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/BurntSushi/toml"
	cdx "github.com/CycloneDX/cyclonedx-go"
	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/sbom"
)

var jre = libpak.BuildModuleDependency{
	ID:       "jre",
	Name:     "Eclipse Temurin JRE",
	Version:  "21.0.13+9",
	URI:      "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.13%2B9/OpenJDK21U-jre_x64_linux_hotspot_21.0.13_9.tar.gz",
	Checksum: "sha256:038086c264806875f3610317acc3455ce8daaf73561349c514efd646bb24a6e9",
	PURLS:    []string{"pkg:generic/eclipse-temurin-jre@21.0.13+9?arch=amd64"},
	CPEs:     []string{"cpe:2.3:a:eclipse:temurin:21.0.13:*:*:*:*:*:*:*"},
	Licenses: []libpak.BuildModuleDependencyLicense{{Type: "GPL-2.0 WITH Classpath-exception-2.0", URI: "https://openjdk.org/legal/gplv2+ce.html"}},
}

func read(t *testing.T, path string) *cdx.BOM {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	bom := &cdx.BOM{}
	if err := cdx.NewBOMDecoder(f, cdx.BOMFileFormatJSON).Decode(bom); err != nil {
		t.Fatal(err)
	}
	return bom
}

func TestForDependency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jre.sbom.cdx.json")
	if err := sbom.Write(path, sbom.ForDependency(jre, sbom.Tool{Name: "ballerina/jre", Version: "0.1.0"})); err != nil {
		t.Fatal(err)
	}
	bom := read(t, path)
	if bom.SpecVersion != cdx.SpecVersion1_5 || bom.SerialNumber != "" || (bom.Metadata != nil && bom.Metadata.Timestamp != "") {
		t.Errorf("spec %s, serial %q, metadata %+v", bom.SpecVersion, bom.SerialNumber, bom.Metadata)
	}
	if tools := *bom.Metadata.Tools.Components; tools[0].Name != "ballerina/jre" || tools[0].Version != "0.1.0" {
		t.Errorf("tools %+v", tools)
	}

	c := (*bom.Components)[0]
	if c.Name != jre.Name || c.Version != jre.Version || c.PackageURL != jre.PURLS[0] || c.CPE != jre.CPEs[0] {
		t.Errorf("component %+v", c)
	}
	if h := (*c.Hashes)[0]; h.Algorithm != cdx.HashAlgoSHA256 || h.Value != "038086c264806875f3610317acc3455ce8daaf73561349c514efd646bb24a6e9" {
		t.Errorf("hash %+v", h)
	}
	if l := (*c.Licenses)[0]; l.Expression != "GPL-2.0 WITH Classpath-exception-2.0" {
		t.Errorf("license %+v", l)
	}
	if r := (*c.ExternalReferences)[0]; r.Type != cdx.ERTypeDistribution || r.URL != jre.URI {
		t.Errorf("reference %+v", r)
	}
}

func TestLicenseIdentifier(t *testing.T) {
	dep := libpak.BuildModuleDependency{Name: "Ballerina", Version: "2201.13.7", Licenses: []libpak.BuildModuleDependencyLicense{{Type: "Apache-2.0", URI: "https://example/LICENSE"}}}
	l := (*sbom.Dependency(dep).Licenses)[0]
	if l.License == nil || l.License.ID != "Apache-2.0" || l.License.URL != "https://example/LICENSE" {
		t.Errorf("license %+v", l)
	}
}

func TestWriteIsReproducible(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")
	for _, p := range []string{a, b} {
		if err := sbom.Write(p, sbom.ForDependency(jre, sbom.Tool{Name: "ballerina/jre", Version: "0.1.0"})); err != nil {
			t.Fatal(err)
		}
	}
	x, _ := os.ReadFile(a)
	y, _ := os.ReadFile(b)
	if !bytes.Equal(x, y) {
		t.Error("the same input gave different files")
	}
}

func TestWriteLayer(t *testing.T) {
	layers := libcnb.Layers{Path: t.TempDir()}
	layer, err := layers.Layer("jre")
	if err != nil {
		t.Fatal(err)
	}
	if err := sbom.WriteLayer(layer, sbom.ForDependency(jre, sbom.Tool{})); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(layers.Path, "jre.sbom.cdx.json")); err != nil {
		t.Error(err)
	}
}

// The lifecycle rejects SBOM files in formats a buildpack doesn't declare.
func TestBuildpacksDeclareCycloneDX(t *testing.T) {
	for _, bp := range []string{"jre", "distribution", "build"} {
		var desc struct {
			Buildpack struct {
				SBOMFormats []string `toml:"sbom-formats"`
			} `toml:"buildpack"`
		}
		if _, err := toml.DecodeFile(filepath.Join("..", "..", "buildpacks", bp, "buildpack.toml"), &desc); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(desc.Buildpack.SBOMFormats, sbom.MediaType) {
			t.Errorf("%s declares %q", bp, desc.Buildpack.SBOMFormats)
		}
	}
}

func TestBallerinaPackageEncodesBuildMetadata(t *testing.T) {
	c := sbom.BallerinaPackage("acme", "greeter", "0.1.0+build.1")
	if c.PackageURL != "pkg:generic/acme/greeter@0.1.0%2Bbuild.1" || c.BOMRef != c.PackageURL || c.Version != "0.1.0+build.1" {
		t.Errorf("got %+v", c)
	}
}

func TestBallerinaPackage(t *testing.T) {
	c := sbom.BallerinaPackage("ballerina", "http", "2.14.1")
	if c.PackageURL != "pkg:generic/ballerina/http@2.14.1" || c.Group != "ballerina" || c.Name != "http" ||
		c.Version != "2.14.1" || c.Type != cdx.ComponentTypeLibrary {
		t.Errorf("component %+v", c)
	}
}

func TestForApplication(t *testing.T) {
	app := sbom.BallerinaPackage("acme", "greeter", "0.1.0")
	app.Type = cdx.ComponentTypeApplication
	path := filepath.Join(t.TempDir(), "app.sbom.cdx.json")
	bom := sbom.ForApplication(app, []cdx.Component{sbom.BallerinaPackage("ballerina", "http", "2.14.1")}, sbom.Tool{Name: "ballerina/build"})
	if err := sbom.Write(path, bom); err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	if got.Metadata.Component.PackageURL != "pkg:generic/acme/greeter@0.1.0" || got.Metadata.Component.Type != cdx.ComponentTypeApplication {
		t.Errorf("metadata component %+v", got.Metadata.Component)
	}
	if len(*got.Components) != 1 || (*got.Components)[0].PackageURL != "pkg:generic/ballerina/http@2.14.1" {
		t.Errorf("components %+v", got.Components)
	}
}
