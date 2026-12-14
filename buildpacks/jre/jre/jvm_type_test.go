package jre_test

import (
	"strings"
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/jre/jre"
)

func TestDependencyID(t *testing.T) {
	for in, want := range map[string]string{"": "jre", "JRE": "jre", "jre": "jre", "JDK": "jdk", " jdk ": "jdk"} {
		got, err := jre.DependencyID(in)
		if err != nil || got != want {
			t.Errorf("DependencyID(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"JRE17", "native", "server-jre"} {
		if _, err := jre.DependencyID(bad); err == nil || !strings.Contains(err.Error(), "use JRE or JDK") {
			t.Errorf("DependencyID(%q): expected rejection, got %v", bad, err)
		}
	}
}
