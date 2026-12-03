package distribution_test

import (
	"testing"

	"github.com/buildpacks/libcnb/v2"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/distribution/distribution"
)

func TestSetBuildEnvironment(t *testing.T) {
	layers := libcnb.Layers{Path: t.TempDir()}
	layer, err := layers.Layer("ballerina")
	if err != nil {
		t.Fatal(err)
	}
	distribution.SetBuildEnvironment(&layer, "2201.13.7", "21")
	for k, want := range map[string]string{
		"BALLERINA_VERSION.override":      "2201.13.7",
		"BALLERINA_JAVA_VERSION.override": "21",
	} {
		if got := layer.BuildEnvironment[k]; got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if len(layer.LaunchEnvironment) != 0 {
		t.Errorf("launch environment %v; the distribution is build-only", layer.LaunchEnvironment)
	}
}
