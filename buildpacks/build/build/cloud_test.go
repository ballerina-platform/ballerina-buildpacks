package build_test

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2/effect"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/build/build"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
)

func TestCloudNotes(t *testing.T) {
	got := build.CloudNotes([]string{
		"cloud.deployment.min_memory",
		"container.copy.files.sourceFile",
		"container.image.base",
		"container.image.name",
		"container.image.tag",
		"container.image.user.run_as",
		"graalvm.builder.base",
		"settings.buildImage",
		"something.else",
	})
	want := []build.CloudNote{
		{false, "Cloud.toml: ignoring cloud.deployment.min_memory: deployment and runtime configuration are the platform's job"},
		{true, "Cloud.toml: ignoring container.image.base: the run image comes from the builder, or pack build --run-image"},
		{false, "Cloud.toml: ignoring container.image.name, container.image.tag: the platform names the image, e.g. pack build <name>"},
		{true, "Cloud.toml: ignoring container.image.user.run_as: the run image decides which user the app runs as"},
		{false, "Cloud.toml: ignoring graalvm.builder.base: native images are not supported"},
		{false, "Cloud.toml: ignoring settings.buildImage: these settings only affect code-to-cloud's own output"},
		{false, "Cloud.toml: ignoring something.else: not a code-to-cloud key this buildpack knows"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

func cloudApp(t *testing.T) (app, pkg string) {
	t.Helper()
	app = t.TempDir()
	pkg = filepath.Join(app, "svc")
	for f, content := range map[string]string{
		"svc/Ballerina.toml":           "[package]\norg = \"acme\"\nname = \"svc\"\nversion = \"0.1.0\"\n",
		"svc/conf/Config.toml":         "port = 8080\n",
		"svc/resources/templates/a.md": "a",
		"shared/data.json":             "{}",
	} {
		p := filepath.Join(app, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return app, pkg
}

func TestResolveCloudFiles(t *testing.T) {
	app, pkg := cloudApp(t)
	got, err := build.ResolveCloudFiles(app, pkg, []project.CopyFile{
		{SourceFile: "conf/Config.toml", Target: "/home/ballerina/Config.toml"},
		{SourceFile: "resources", Target: "/home/ballerina/resources"},
		{SourceFile: "../shared/data.json", Target: "/opt/data/"},
		{SourceFile: "conf/Config.toml", Target: "conf/Config.toml"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []build.CloudFile{
		{Source: filepath.Join(pkg, "conf/Config.toml"), Target: "/home/ballerina/Config.toml", Path: "home/ballerina/Config.toml"},
		{Source: filepath.Join(pkg, "resources"), Target: "/home/ballerina/resources", Path: "home/ballerina/resources"},
		{Source: filepath.Join(app, "shared/data.json"), Target: "/opt/data/data.json", Path: "opt/data/data.json"},
		{Source: filepath.Join(pkg, "conf/Config.toml"), Target: "/home/ballerina/conf/Config.toml", Path: "home/ballerina/conf/Config.toml"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
	if !got[0].IsConfig() || got[1].IsConfig() {
		t.Error("IsConfig is wrong")
	}
}

func TestResolveCloudFilesRejects(t *testing.T) {
	app, pkg := cloudApp(t)
	for name, f := range map[string]project.CopyFile{
		"missing target":   {SourceFile: "conf/Config.toml"},
		"absolute source":  {SourceFile: "/etc/passwd", Target: "/x"},
		"outside the app":  {SourceFile: "../../x", Target: "/x"},
		"missing source":   {SourceFile: "nope.txt", Target: "/x"},
		"root as a target": {SourceFile: "resources", Target: "/"},
	} {
		if _, err := build.ResolveCloudFiles(app, pkg, []project.CopyFile{f}); err == nil || !strings.Contains(err.Error(), "Cloud.toml") {
			t.Errorf("%s: expected a Cloud.toml error, got %v", name, err)
		}
	}
}

func TestResolveCloudFilesRejectsLinksOutside(t *testing.T) {
	app, pkg := cloudApp(t)
	secret := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(pkg, "token")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pkg, "linked"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(pkg, "linked", "token")); err != nil {
		t.Fatal(err)
	}
	// A link to a directory inside the application that holds a link outside it.
	if err := os.Symlink(filepath.Join(pkg, "linked"), filepath.Join(pkg, "dir-link")); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"token", "linked", "dir-link"} {
		_, err := build.ResolveCloudFiles(app, pkg, []project.CopyFile{{SourceFile: src, Target: "/x/"}})
		if err == nil || !strings.Contains(err.Error(), "outside the application") {
			t.Errorf("%s: expected a link outside the application, got %v", src, err)
		}
	}

	// A link that stays inside the application is copied as usual.
	if err := os.Symlink(filepath.Join(pkg, "conf", "Config.toml"), filepath.Join(pkg, "config-link")); err != nil {
		t.Fatal(err)
	}
	if _, err := build.ResolveCloudFiles(app, pkg, []project.CopyFile{{SourceFile: "config-link", Target: "/x/"}}); err != nil {
		t.Errorf("link inside the application: %v", err)
	}
}

// cloudBal stands in for bal build and writes the JAR.
type cloudBal struct{}

func (cloudBal) Execute(e effect.Execution) error {
	jar := filepath.Join(e.Dir, "target", "bin", "svc.jar")
	if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
		return err
	}
	return os.WriteFile(jar, []byte("jar"), 0o644)
}

func TestBuildCopiesCloudFiles(t *testing.T) {
	app, pkg := cloudApp(t)
	if err := os.WriteFile(filepath.Join(pkg, "Cloud.toml"), []byte(`
[container.image]
tag = "v1"

[[container.copy.files]]
sourceFile = "conf/Config.toml"
target = "/home/ballerina/Config.toml"

[[container.copy.files]]
sourceFile = "resources"
target = "/home/ballerina/resources"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BP_BALLERINA_PROJECT_PATH", "svc")
	out := &bytes.Buffer{}
	ctx := libcnb.BuildContext{ApplicationPath: app, Layers: libcnb.Layers{Path: t.TempDir()}}
	result, err := (build.Build{Logger: log.NewPaketoLogger(out), Executor: cloudBal{}}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}

	var layer *libcnb.Layer
	for i, l := range result.Layers {
		if l.Name == "cloud-files" {
			layer = &result.Layers[i]
		}
	}
	if layer == nil {
		t.Fatal("no cloud-files layer")
	}
	if !layer.LayerTypes.Launch || layer.LayerTypes.Build || layer.LayerTypes.Cache {
		t.Errorf("layer types %+v", layer.LayerTypes)
	}
	config := filepath.Join(layer.Path, "home/ballerina/Config.toml")
	if got := layer.LaunchEnvironment["BAL_CONFIG_FILES.default"]; got != config {
		t.Errorf("BAL_CONFIG_FILES = %q, want %q", got, config)
	}
	for _, f := range []string{config, filepath.Join(layer.Path, "home/ballerina/resources/templates/a.md")} {
		if _, err := os.Stat(f); err != nil {
			t.Error(err)
		}
	}
	// The source is gone from the application directory, but the copies stay.
	if _, err := os.Stat(filepath.Join(pkg, "conf/Config.toml")); err == nil {
		t.Error("the source was not removed")
	}
	if !strings.Contains(out.String(), "ignoring container.image.tag") {
		t.Errorf("log lacks the ignored key:\n%s", out)
	}
}
