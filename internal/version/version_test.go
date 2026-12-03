package version_test

import (
	"strings"
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/version"
)

// Deliberately unsorted, like Central's own list.
var available = []version.Distribution{
	{Version: "2201.13.7", JavaVersion: "21.0.5+11"},
	{Version: "2201.8.5", JavaVersion: "17.0.7+7"},
	{Version: "2201.14.1", JavaVersion: "25.0.3+9"},
	{Version: "2201.13.0", JavaVersion: "21.0.5+11"},
}

func TestResolvePrecedence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		override string
		project  project.Project
		want     string
		source   version.Source
		pinned   bool
	}{
		{"nothing set picks newest", "", project.Project{}, "2201.14.1", version.SourceLatest, false},
		{"Dependencies.toml", "", project.Project{DependenciesDistribution: "2201.13.7"}, "2201.13.7", version.SourceDependencies, true},
		{"Ballerina.toml beats Dependencies.toml", "", project.Project{Distribution: "2201.13.0", DependenciesDistribution: "2201.13.7"}, "2201.13.0", version.SourceBallerina, true},
		{"override beats files", "2201.8.5", project.Project{Distribution: "2201.13.0"}, "2201.8.5", version.SourceEnv, true},
		{"override constraint", "2201.13.*", project.Project{}, "2201.13.7", version.SourceEnv, true},
		{"override latest", "latest", project.Project{Distribution: "2201.13.0"}, "2201.14.1", version.SourceEnv, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := version.Resolve(tc.override, tc.project, available)
			if err != nil {
				t.Fatal(err)
			}
			if r.Distribution.Version != tc.want || r.Source != tc.source || r.Pinned != tc.pinned {
				t.Errorf("got %+v", r)
			}
		})
	}
}

func TestResolveExactPinMissing(t *testing.T) {
	_, err := version.Resolve("", project.Project{Distribution: "2201.13.3"}, available)
	if err == nil || !strings.Contains(err.Error(), "2201.13.3") || !strings.Contains(err.Error(), "2201.8.5 to 2201.14.1") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestResolveBadOverride(t *testing.T) {
	if _, err := version.Resolve("not-a-version!", project.Project{}, available); err == nil {
		t.Fatal("expected an error")
	}
}

func TestJavaMajor(t *testing.T) {
	for in, want := range map[string]string{"21.0.5+11": "21", "25.0.3+9": "25", "8.0.265+1": "8", "17": "17"} {
		if got := (version.Distribution{JavaVersion: in}).JavaMajor(); got != want {
			t.Errorf("JavaMajor(%q) = %q", in, got)
		}
	}
}

func TestFromMetadata(t *testing.T) {
	md := map[string]interface{}{
		version.MetadataKey: []map[string]interface{}{
			{"version": "2201.13.7", "java-version": "21.0.5+11"},
		},
	}
	got, err := version.FromMetadata(md)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].JavaMajor() != "21" {
		t.Errorf("got %+v", got)
	}
	if _, err := version.FromMetadata(map[string]interface{}{}); err == nil {
		t.Error("expected an error for missing table")
	}
}
