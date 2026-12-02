package build_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/build/build"
)

func packageDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{
		"Ballerina.toml",
		"Config.toml",
		"main.bal",
		"resources/security/keystore.p12",
		"resources/templates/a.html",
		"resources/templates/nested/b.html",
		"resources/Config.toml",
		"static/index.html",
	} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestIncludeFiles(t *testing.T) {
	all := []string{
		"resources/security/keystore.p12",
		"resources/templates/a.html",
		"resources/templates/nested/b.html",
	}
	for _, tc := range []struct {
		name     string
		patterns string
		want     []string
	}{
		{"empty", "", nil},
		{"directory selects its contents", "resources", all},
		{"double star", "resources/**", all},
		{"trailing slash", "resources/", all},
		{"star matches files and directories", "resources/templates/*", []string{"resources/templates/a.html", "resources/templates/nested/b.html"}},
		{"star does not cross directories", "resources/*.p12", nil},
		{"double star in the middle", "resources/**/*.html", []string{"resources/templates/a.html", "resources/templates/nested/b.html"}},
		{"any depth", "**/*.html", []string{"resources/templates/a.html", "resources/templates/nested/b.html", "static/index.html"}},
		{"several patterns", "static : resources/security/*.p12", []string{"resources/security/keystore.p12", "static/index.html"}},
		{"single file", "main.bal", []string{"main.bal"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := build.IncludeFiles(packageDir(t), tc.patterns)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Files, tc.want) {
				t.Errorf("got %q, want %q", got.Files, tc.want)
			}
		})
	}
}

func TestIncludeFilesSkipsConfigToml(t *testing.T) {
	got, err := build.IncludeFiles(packageDir(t), "**")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Config.toml", "resources/Config.toml"}
	if !reflect.DeepEqual(got.Skipped, want) {
		t.Errorf("skipped %q, want %q", got.Skipped, want)
	}
	for _, f := range got.Files {
		if filepath.Base(f) == "Config.toml" {
			t.Errorf("%s should not be included", f)
		}
	}
}

func TestIncludeFilesReportsUnmatched(t *testing.T) {
	got, err := build.IncludeFiles(packageDir(t), "resources:missing/**")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"missing/**"}; !reflect.DeepEqual(got.Unmatched, want) {
		t.Errorf("unmatched %q, want %q", got.Unmatched, want)
	}
}

func TestIncludeFilesRejectsBadPatterns(t *testing.T) {
	for _, p := range []string{"/etc/passwd", "../secrets", "resources/../../x", "res[ources"} {
		if _, err := build.IncludeFiles(packageDir(t), p); err == nil || !strings.Contains(err.Error(), "BP_BALLERINA_INCLUDE_FILES") {
			t.Errorf("%q: expected rejection, got %v", p, err)
		}
	}
}
