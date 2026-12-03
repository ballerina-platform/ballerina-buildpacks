package build_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2/effect"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/build/build"
)

// fakeJava answers java -version with a fixed release and writes the JAR for bal build.
type fakeJava struct {
	version string
	ran     []string
}

func (f *fakeJava) Execute(e effect.Execution) error {
	f.ran = append(f.ran, e.Command)
	switch e.Command {
	case "java":
		_, err := fmt.Fprintf(e.Stderr, "openjdk version \"%s\" 2025-10-21 LTS\n", f.version)
		return err
	case "bal":
		jar := filepath.Join(e.Dir, "target", "bin", "app.jar")
		if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
			return err
		}
		return os.WriteFile(jar, []byte("jar"), 0o644)
	}
	return fmt.Errorf("unexpected command %s", e.Command)
}

func javaCheckContext(t *testing.T) libcnb.BuildContext {
	t.Helper()
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "Ballerina.toml"), []byte("[package]\norg = \"acme\"\nname = \"app\"\nversion = \"0.1.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return libcnb.BuildContext{ApplicationPath: app, Layers: libcnb.Layers{Path: t.TempDir()}}
}

func TestBuildChecksJavaRelease(t *testing.T) {
	for _, tc := range []struct {
		name, required, have string
		wantErr              string
	}{
		{"same release", "21", "21.0.13", ""},
		{"newer release", "21", "25.0.5", ""},
		{"older release", "25", "21.0.13", "set BP_JVM_VERSION=25"},
		{"Java 8 style version", "11", "1.8.0_392", "set BP_JVM_VERSION=11"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BALLERINA_JAVA_VERSION", tc.required)
			exec := &fakeJava{version: tc.have}
			_, err := (build.Build{Logger: log.NewPaketoLogger(&bytes.Buffer{}), Executor: exec}).Build(javaCheckContext(t))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected an error mentioning %q, got %v", tc.wantErr, err)
			}
			if strings.Join(exec.ran, ",") != "java" {
				t.Errorf("bal ran after the check failed: %q", exec.ran)
			}
		})
	}
}

func TestBuildSkipsJavaCheckWithoutRequiredRelease(t *testing.T) {
	t.Setenv("BALLERINA_JAVA_VERSION", "")
	exec := &fakeJava{}
	if _, err := (build.Build{Logger: log.NewPaketoLogger(&bytes.Buffer{}), Executor: exec}).Build(javaCheckContext(t)); err != nil {
		t.Fatal(err)
	}
	if strings.Join(exec.ran, ",") != "bal" {
		t.Errorf("ran %q", exec.ran)
	}
}
