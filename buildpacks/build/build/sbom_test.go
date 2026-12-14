package build_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	cdx "github.com/CycloneDX/cyclonedx-go"
	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2/effect"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/build/build"
)

// sbomBal stands in for bal build: it writes the JAR and rewrites Dependencies.toml, as bal does.
type sbomBal struct{}

func (sbomBal) Execute(e effect.Execution) error {
	jar := filepath.Join(e.Dir, "target", "bin", "greeter.jar")
	if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(jar, []byte("jar"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.Dir, "Dependencies.toml"), []byte(`
[ballerina]
dependencies-toml-version = "2"
distribution-version = "2201.13.7"

[[package]]
org = "acme"
name = "greeter"
version = "0.1.0"

[[package]]
org = "ballerina"
name = "http"
version = "2.14.1"

[[package]]
org = "ballerina"
name = "lang.value"
version = "0.0.0"

[[package]]
org = "ballerina"
name = "test"
version = "0.0.0"
scope = "testOnly"
`), 0o644)
}

func TestBuildWritesAppSBOM(t *testing.T) {
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "Ballerina.toml"), []byte("[package]\norg = \"acme\"\nname = \"greeter\"\nversion = \"0.1.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Before the build, Dependencies.toml is stale; the SBOM must come from bal's rewrite.
	if err := os.WriteFile(filepath.Join(app, "Dependencies.toml"), []byte("[[package]]\norg = \"ballerina\"\nname = \"old\"\nversion = \"1.0.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := libcnb.BuildContext{
		ApplicationPath: app,
		Layers:          libcnb.Layers{Path: t.TempDir()},
		Buildpack:       libcnb.Buildpack{Info: libcnb.BuildpackInfo{ID: "ballerina/build", Version: "0.1.0"}},
	}
	if _, err := (build.Build{Logger: log.NewPaketoLogger(&bytes.Buffer{}), Executor: sbomBal{}}).Build(ctx); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(filepath.Join(ctx.Layers.Path, "app.sbom.cdx.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	bom := &cdx.BOM{}
	if err := cdx.NewBOMDecoder(f, cdx.BOMFileFormatJSON).Decode(bom); err != nil {
		t.Fatal(err)
	}
	if bom.Metadata.Component.PackageURL != "pkg:generic/acme/greeter@0.1.0" {
		t.Errorf("application %+v", bom.Metadata.Component)
	}
	var purls []string
	for _, c := range *bom.Components {
		purls = append(purls, c.PackageURL)
	}
	want := []string{"pkg:generic/ballerina/http@2.14.1", "pkg:generic/ballerina/lang.value@0.0.0"}
	if len(purls) != len(want) || purls[0] != want[0] || purls[1] != want[1] {
		t.Errorf("components %q, want %q", purls, want)
	}
}
