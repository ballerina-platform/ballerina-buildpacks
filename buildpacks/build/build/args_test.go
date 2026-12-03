package build_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/build/build"
)

func TestArgs(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   build.Options
		want []string
	}{
		{"defaults", build.Options{Sticky: true}, []string{"build", "--sticky"}},
		{"offline", build.Options{Sticky: true, Offline: true}, []string{"build", "--sticky", "--offline"}},
		{"not sticky", build.Options{}, []string{"build"}},
		{"extra args keep quoting", build.Options{ExtraArgs: `--export-openapi --target-dir "out dir"`}, []string{"build", "--export-openapi", "--target-dir", "out dir"}},
		{"no expansion", build.Options{ExtraArgs: `$(whoami) $HOME`}, []string{"build", "$(whoami)", "$HOME"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := build.Args(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestArgsRejectsOwnedFlags(t *testing.T) {
	for _, extra := range []string{"--cloud=k8s", "--cloud k8s", "-o x.jar", "--output=x", "--graalvm"} {
		_, err := build.Args(build.Options{ExtraArgs: extra})
		if err == nil || !strings.Contains(err.Error(), "cannot contain") {
			t.Errorf("%q: expected rejection, got %v", extra, err)
		}
	}
}

func TestArgsRejectsShellOperators(t *testing.T) {
	for _, extra := range []string{"--offline ; rm -rf /", "--a && --b", "--a | tee x"} {
		_, err := build.Args(build.Options{ExtraArgs: extra})
		if err == nil || !strings.Contains(err.Error(), "shell operator") {
			t.Errorf("%q: expected rejection, got %v", extra, err)
		}
	}
}

func TestArgsRejectsUnbalancedQuotes(t *testing.T) {
	if _, err := build.Args(build.Options{ExtraArgs: `--x "unterminated`}); err == nil {
		t.Error("expected a parse error")
	}
}

func TestTestArgs(t *testing.T) {
	for _, tc := range []struct {
		in   build.Options
		want []string
	}{
		{build.Options{Sticky: true}, []string{"test", "--sticky"}},
		{build.Options{Sticky: true, Offline: true}, []string{"test", "--sticky", "--offline"}},
		{build.Options{}, []string{"test"}},
		{build.Options{Sticky: true, ExtraArgs: "--export-openapi"}, []string{"test", "--sticky"}},
	} {
		if got := build.TestArgs(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("TestArgs(%+v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestArgsFromExtensions(t *testing.T) {
	got, err := build.Args(build.Options{
		Sticky:        true,
		ExtensionArgs: " --export-openapi --observability-included",
		ExtraArgs:     "--target-dir out",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"build", "--sticky", "--export-openapi", "--observability-included", "--target-dir", "out"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestArgsFromExtensionsAreChecked(t *testing.T) {
	for extra, want := range map[string]string{
		"--cloud=docker":           "BALLERINA_EXTRA_BUILD_ARGS cannot contain --cloud",
		"--export-openapi; rm -rf": "BALLERINA_EXTRA_BUILD_ARGS \"--export-openapi; rm -rf\" contains a shell operator",
		`--x "unterminated`:        "unable to parse BALLERINA_EXTRA_BUILD_ARGS",
	} {
		_, err := build.Args(build.Options{ExtensionArgs: extra})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: expected %q, got %v", extra, want, err)
		}
	}
}
