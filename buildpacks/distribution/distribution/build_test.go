package distribution_test

import (
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/distribution/distribution"
)

func TestCentralDependency(t *testing.T) {
	loc := "https://dist.ballerina.io/downloads/2201.14.2/ballerina-2201.14.2.zip"
	dep, err := distribution.CentralDependency("2201.14.2", loc, hash)
	if err != nil {
		t.Fatal(err)
	}
	if dep.ID != "ballerina" || dep.Version != "2201.14.2" || dep.URI != loc ||
		string(dep.GetChecksum()) != "sha256:"+hash || dep.GetPURLS()[0] != "pkg:generic/ballerina@2201.14.2" {
		t.Errorf("got %+v", dep)
	}
	// No ?arch= in the PURL: the zip runs on every architecture.
	if arch, err := dep.GetArch(); err != nil || arch == "" {
		t.Errorf("arch %q, %v", arch, err)
	}
}

func TestCentralDependencyRejectsBadInput(t *testing.T) {
	for name, in := range map[string][2]string{
		"no hash":    {"https://dist.ballerina.io/x.zip", ""},
		"short hash": {"https://dist.ballerina.io/x.zip", "abc"},
		"not https":  {"http://dist.ballerina.io/x.zip", hash},
		"not a URL":  {"dist.ballerina.io/x.zip", hash},
	} {
		if _, err := distribution.CentralDependency("2201.14.2", in[0], in[1]); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
