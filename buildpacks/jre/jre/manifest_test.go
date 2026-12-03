package jre_test

import (
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/paketo-buildpacks/libpak/v2"
)

// Every JRE in the shipped manifest must be selectable by the constraint the buildpack builds
// from a Java release, such as "21.*", on both architectures.
func TestManifestResolvesEveryJavaRelease(t *testing.T) {
	var bp struct {
		Metadata map[string]interface{} `toml:"metadata"`
	}
	if _, err := toml.DecodeFile("../buildpack.toml", &bp); err != nil {
		t.Fatal(err)
	}
	md, err := libpak.NewBuildModuleMetadata(bp.Metadata)
	if err != nil {
		t.Fatal(err)
	}

	releases := map[string]bool{}
	for _, d := range md.Dependencies {
		major, _, _ := strings.Cut(d.Version, ".")
		releases[major] = true
	}
	if len(releases) == 0 {
		t.Fatal("the manifest lists no JREs")
	}

	for _, arch := range []string{"amd64", "arm64"} {
		t.Setenv("BP_ARCH", arch)
		dr, err := libpak.NewDependencyResolver(md, "")
		if err != nil {
			t.Fatal(err)
		}
		for major := range releases {
			dep, err := dr.Resolve("jre", major+".*")
			if err != nil {
				t.Errorf("Java %s on %s: %v", major, arch, err)
				continue
			}
			if !strings.Contains(dep.GetPURLS()[0], "?arch="+arch) {
				t.Errorf("Java %s on %s resolved %s", major, arch, dep.GetPURLS()[0])
			}
		}
	}
}
