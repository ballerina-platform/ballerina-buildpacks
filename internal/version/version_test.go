package version_test

import (
	"errors"
	"reflect"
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
		{"Ballerina.toml", "", project.Project{Distribution: "2201.13.0"}, "2201.13.0", version.SourceBallerina, true},
		{"Dependencies.toml beats Ballerina.toml", "", project.Project{Distribution: "2201.13.0", DependenciesDistribution: "2201.13.7"}, "2201.13.7", version.SourceDependencies, true},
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

func TestResolveMismatch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		project project.Project
		want    *version.Mismatch
	}{
		{"differ", project.Project{Distribution: "2201.13.0", DependenciesDistribution: "2201.13.7"},
			&version.Mismatch{Dependencies: "2201.13.7", Ballerina: "2201.13.0"}},
		{"same", project.Project{Distribution: "2201.13.7", DependenciesDistribution: "2201.13.7"}, nil},
		{"only Dependencies.toml", project.Project{DependenciesDistribution: "2201.13.7"}, nil},
		{"only Ballerina.toml", project.Project{Distribution: "2201.13.7"}, nil},
		{"unparsable Ballerina.toml value is reported, not fatal", project.Project{Distribution: "swan-lake", DependenciesDistribution: "2201.13.7"},
			&version.Mismatch{Dependencies: "2201.13.7", Ballerina: "swan-lake"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := version.Resolve("", tc.project, available)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(r.Mismatch, tc.want) {
				t.Errorf("got %+v, want %+v", r.Mismatch, tc.want)
			}
		})
	}
}

func TestResolveMismatchIgnoredWithOverride(t *testing.T) {
	r, err := version.Resolve("2201.8.5", project.Project{Distribution: "2201.13.0", DependenciesDistribution: "2201.13.7"}, available)
	if err != nil {
		t.Fatal(err)
	}
	if r.Mismatch != nil {
		t.Errorf("expected no mismatch when BP_BALLERINA_VERSION is set, got %+v", r.Mismatch)
	}
}

func TestMismatchString(t *testing.T) {
	got := version.Mismatch{Dependencies: "2201.13.7", Ballerina: "2201.13.0"}.String()
	for _, want := range []string{"Dependencies.toml", "2201.13.7", "Ballerina.toml", "2201.13.0", "using 2201.13.7"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q does not mention %q", got, want)
		}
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

func TestNotAvailableErrorIsExactOnlyForVersions(t *testing.T) {
	for _, tc := range []struct {
		override string
		project  project.Project
		exact    bool
	}{
		{"", project.Project{Distribution: "2201.13.3"}, true},
		{"", project.Project{DependenciesDistribution: "2201.13.3"}, true},
		{"2201.13.3", project.Project{}, true},
		{"2201.15.*", project.Project{}, false},
		{"2201.15", project.Project{}, false},
		{">= 2201.15.0", project.Project{}, false},
	} {
		_, err := version.Resolve(tc.override, tc.project, available)
		var missing *version.NotAvailableError
		if !errors.As(err, &missing) {
			t.Errorf("%q %+v: expected NotAvailableError, got %v", tc.override, tc.project, err)
			continue
		}
		if missing.Exact != tc.exact {
			t.Errorf("%q %+v: Exact = %v", tc.override, tc.project, missing.Exact)
		}
	}
}

func TestJavaReleases(t *testing.T) {
	got := version.JavaReleases(available)
	if strings.Join(got, ",") != "17,21,25" {
		t.Errorf("got %q", got)
	}
}

func TestNotAvailableErrorCarriesMismatch(t *testing.T) {
	_, err := version.Resolve("", project.Project{Distribution: "2201.13.0", DependenciesDistribution: "2201.99.0"}, available)
	var missing *version.NotAvailableError
	if !errors.As(err, &missing) {
		t.Fatalf("expected NotAvailableError, got %v", err)
	}
	want := &version.Mismatch{Dependencies: "2201.99.0", Ballerina: "2201.13.0"}
	if !reflect.DeepEqual(missing.Mismatch, want) {
		t.Errorf("got %+v, want %+v", missing.Mismatch, want)
	}
}

func TestResolveLeavesLatestOnlineToTheCaller(t *testing.T) {
	_, err := version.Resolve("latest-online", project.Project{}, available)
	if err == nil || !strings.Contains(err.Error(), "Central") {
		t.Errorf("expected an error, got %v", err)
	}
}
