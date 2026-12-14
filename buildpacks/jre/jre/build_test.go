package jre_test

import (
	"strings"
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/jre/jre"
)

func TestSelectJava(t *testing.T) {
	for _, tc := range []struct {
		name, requested, override, want string
		warns                           bool
	}{
		{"plan only", "21", "", "21", false},
		{"override only", "", "17", "17", false},
		{"same release", "21", "21", "21", false},
		{"higher release warns", "21", "25", "25", true},
		{"higher release with a version", "21", "25.0.5", "25.0.5", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, warning, err := jre.SelectJava(tc.requested, tc.override)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want || (warning != "") != tc.warns {
				t.Errorf("got %q, warning %q", got, warning)
			}
		})
	}
}

func TestSelectJavaFails(t *testing.T) {
	for _, tc := range []struct {
		name, requested, override, want string
	}{
		{"lower release", "21", "17", "lower than Java 21"},
		{"lower release with a version", "25", "21.0.5", "lower than Java 25"},
		{"nothing requested", "", "", "set BP_JVM_VERSION"},
		{"not a release", "21", "latest", "not a Java release"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := jre.SelectJava(tc.requested, tc.override)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("expected an error mentioning %q, got %v", tc.want, err)
			}
		})
	}
}
