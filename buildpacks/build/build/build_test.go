package build_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2/effect"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/build/build"
)

// fakeBal records the bal commands and, for bal build, writes the JAR bal would write.
type fakeBal struct {
	calls    [][]string
	failTest bool
}

func (f *fakeBal) Execute(e effect.Execution) error {
	f.calls = append(f.calls, e.Args)
	if !strings.Contains(strings.Join(e.Env, "\n"), build.BallerinaHomeEnv+"=") {
		return errors.New("bal ran without " + build.BallerinaHomeEnv)
	}
	switch e.Args[0] {
	case "test":
		if f.failTest {
			return errors.New("exit status 1")
		}
	case "build":
		jar := filepath.Join(e.Dir, "target", "bin", "app.jar")
		if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
			return err
		}
		return os.WriteFile(jar, []byte("jar"), 0o644)
	}
	return nil
}

func buildContext(t *testing.T) libcnb.BuildContext {
	t.Helper()
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "Ballerina.toml"), []byte("[package]\norg = \"acme\"\nname = \"app\"\nversion = \"0.1.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return libcnb.BuildContext{
		ApplicationPath: app,
		Layers:          libcnb.Layers{Path: t.TempDir()},
		Buildpack: libcnb.Buildpack{Metadata: map[string]interface{}{
			"configurations": []map[string]interface{}{
				{"name": "BP_BALLERINA_STICKY", "default": "true"},
				{"name": "BP_BALLERINA_OFFLINE", "default": "false"},
				{"name": "BP_BALLERINA_RUN_TESTS", "default": "false"},
			},
		}},
	}
}

func TestBuildRunsNoTestsByDefault(t *testing.T) {
	bal := &fakeBal{}
	if _, err := (build.Build{Logger: log.NewPaketoLogger(&bytes.Buffer{}), Executor: bal}).Build(buildContext(t)); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"build", "--sticky"}}; !reflect.DeepEqual(bal.calls, want) {
		t.Errorf("bal calls %q, want %q", bal.calls, want)
	}
}

func TestBuildRunsTestsFirst(t *testing.T) {
	t.Setenv("BP_BALLERINA_RUN_TESTS", "true")
	t.Setenv("BP_BALLERINA_OFFLINE", "true")
	t.Setenv("BP_BALLERINA_BUILD_ARGS", "--export-openapi")
	bal := &fakeBal{}
	if _, err := (build.Build{Logger: log.NewPaketoLogger(&bytes.Buffer{}), Executor: bal}).Build(buildContext(t)); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"test", "--sticky", "--offline"}, {"build", "--sticky", "--offline", "--export-openapi"}}
	if !reflect.DeepEqual(bal.calls, want) {
		t.Errorf("bal calls %q, want %q", bal.calls, want)
	}
}

func TestBuildFailsWhenTestsFail(t *testing.T) {
	t.Setenv("BP_BALLERINA_RUN_TESTS", "true")
	bal := &fakeBal{failTest: true}
	_, err := (build.Build{Logger: log.NewPaketoLogger(&bytes.Buffer{}), Executor: bal}).Build(buildContext(t))
	if err == nil || !strings.Contains(err.Error(), "bal test failed") || !strings.Contains(err.Error(), "BP_BALLERINA_RUN_TESTS") {
		t.Fatalf("expected a test failure, got %v", err)
	}
	if len(bal.calls) != 1 {
		t.Errorf("bal build ran after failing tests: %q", bal.calls)
	}
}
