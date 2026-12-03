package project_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, project.BallerinaToml, `
# distribution = "1.0.0" in a comment must not be picked up
[package]
org = "acme"
name = "greeter"
version = "0.1.0"
distribution = "2201.13.0"

[build-options]
observabilityIncluded = true
cloud = "k8s"
`)
	write(t, dir, project.DependenciesToml, `
[ballerina]
dependencies-toml-version = "2"
distribution-version = "2201.13.7"

[[package]]
org = "acme"
name = "greeter"
version = "0.1.0"
dependencies = [
	{org = "ballerina", name = "http"}
]
modules = [
	{org = "acme", packageName = "greeter", moduleName = "greeter"}
]

[[package]]
org = "ballerina"
name = "http"
version = "2.14.1"
dependencies = [
	{org = "ballerina", name = "jballerina.java"}
]

[[package]]
org = "ballerina"
name = "test"
version = "0.0.0"
scope = "testOnly"
`)

	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Distribution != "2201.13.0" || p.DependenciesDistribution != "2201.13.7" {
		t.Errorf("distributions = %q, %q", p.Distribution, p.DependenciesDistribution)
	}
	if p.Org != "acme" || p.Name != "greeter" || p.Version != "0.1.0" || p.Cloud != "k8s" {
		t.Errorf("unexpected project %+v", p)
	}
	want := []project.Package{
		{Org: "acme", Name: "greeter", Version: "0.1.0"},
		{Org: "ballerina", Name: "http", Version: "2.14.1"},
		{Org: "ballerina", Name: "test", Version: "0.0.0", Scope: "testOnly"},
	}
	if !reflect.DeepEqual(p.Packages, want) {
		t.Errorf("packages %+v", p.Packages)
	}
	if p.Packages[1].TestOnly() || !p.Packages[2].TestOnly() {
		t.Error("TestOnly is wrong")
	}
}

func TestLoadWithoutDependenciesToml(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, project.BallerinaToml, "[package]\norg = \"acme\"\nname = \"x\"\nversion = \"0.1.0\"\n")

	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Distribution != "" || p.DependenciesDistribution != "" {
		t.Errorf("expected no distribution, got %+v", p)
	}
}

func TestLoadRejectsBadToml(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, project.BallerinaToml, "[package\n")
	if _, err := project.Load(dir); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestDir(t *testing.T) {
	app := t.TempDir()
	for _, tc := range []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", app, false},
		{"services/greeter", filepath.Join(app, "services/greeter"), false},
		{"../elsewhere", "", true},
		{"/abs", "", true},
	} {
		got, err := project.Dir(app, tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("Dir(%q) = %q, %v", tc.in, got, err)
		}
	}
}
