package distribution_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/buildpacks/libcnb/v2"
)

func TestDetectPassesJavaReleaseToBuild(t *testing.T) {
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "Ballerina.toml"), []byte("[package]\ndistribution = \"2201.13.7\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := detect(t, &fakeCentral{list: centralList}, libcnb.DetectContext{
		ApplicationPath: app,
		Buildpack: libcnb.Buildpack{Metadata: map[string]interface{}{
			"ballerina-distributions": []map[string]interface{}{
				{"version": "2201.13.7", "java-version": "21.0.5+11"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range r.Plans[0].Requires {
		if req.Name == "ballerina" && req.Metadata["java-version"] != "21" {
			t.Errorf("ballerina metadata %+v", req.Metadata)
		}
		if req.Name == "jre" && req.Metadata["version"] != "21" {
			t.Errorf("jre metadata %+v", req.Metadata)
		}
	}
}
