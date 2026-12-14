package project_test

import (
	"reflect"
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
)

func TestLoadCloud(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, project.CloudToml, `
[container.image]
repository = "acme"
name = "greeter"
tag = "v1"

[[container.copy.files]]
sourceFile = "./conf/Config.toml"
target = "/home/ballerina/Config.toml"

[[container.copy.files]]
sourceFile = " resources "
target = "/home/ballerina/resources"

[cloud.deployment]
min_memory = "100Mi"

[[cloud.config.files]]
file = "./conf/Config.toml"
`)
	c, err := project.LoadCloud(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantFiles := []project.CopyFile{
		{SourceFile: "./conf/Config.toml", Target: "/home/ballerina/Config.toml"},
		{SourceFile: "resources", Target: "/home/ballerina/resources"},
	}
	if !reflect.DeepEqual(c.CopyFiles, wantFiles) {
		t.Errorf("copy files %+v", c.CopyFiles)
	}
	wantKeys := []string{
		"cloud.config.files.file",
		"cloud.deployment.min_memory",
		"container.copy.files.sourceFile",
		"container.copy.files.target",
		"container.image.name",
		"container.image.repository",
		"container.image.tag",
	}
	if !reflect.DeepEqual(c.Keys, wantKeys) {
		t.Errorf("keys %q", c.Keys)
	}
}

func TestLoadCloudMissing(t *testing.T) {
	c, err := project.LoadCloud(t.TempDir())
	if err != nil || c != nil {
		t.Errorf("got %+v, %v", c, err)
	}
}

func TestLoadCloudRejectsBadToml(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, project.CloudToml, "[container\n")
	if _, err := project.LoadCloud(dir); err == nil {
		t.Error("expected a parse error")
	}
}
