package java_test

import (
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/java"
)

func TestMajor(t *testing.T) {
	for in, want := range map[string]int{
		"21": 21, "21.0.5+11": 21, "25.0.5.1+2": 25, "1.8.0_392": 8, "17-ea": 17, " 11 ": 11,
	} {
		got, err := java.Major(in)
		if err != nil || got != want {
			t.Errorf("Major(%q) = %d, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "abc", "jdk-21"} {
		if _, err := java.Major(bad); err == nil {
			t.Errorf("Major(%q): expected an error", bad)
		}
	}
}

func TestCompare(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"21.0.5+11", "21.0.5+11", 0},
		{"21.0.13+9", "21.0.5+11", 1},
		{"21.0.5+9", "21.0.5+11", -1},
		{"11.0.33.1+1", "11.0.33+10", 1},
		{"25.0.5+100000002", "25.0.5+8", 1},
		{"25.0.5+100000002.0.LTS", "25.0.5+8", 1},
		{"25.0.3+9", "25.0.5+8", -1},
		{"17", "17.0.0+0", 0},
		{"11.0.33+100000001", "11.0.33.1+1", 0},
		{"11.0.33.1+1", "11.0.33+100000001", 0},
		{"21.0.13+100000002.0.LTS", "21.0.13.1+2", 0},
		{"11.0.33+100000001", "11.0.33.1+2", -1},
		{"11.0.33+200000001", "11.0.33.1+9", 1},
	} {
		got, err := java.Compare(tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Errorf("Compare(%q, %q) = %d, %v; want %d", tc.a, tc.b, got, err, tc.want)
		}
	}
	for _, bad := range [][2]string{{"x", "21"}, {"21", "21.0.5+x"}, {"1.2.3.4.5", "1"}} {
		if _, err := java.Compare(bad[0], bad[1]); err == nil {
			t.Errorf("Compare(%q, %q): expected an error", bad[0], bad[1])
		}
	}
}

func TestFromVersionOutput(t *testing.T) {
	for out, want := range map[string]string{
		"openjdk version \"21.0.5\" 2024-10-15 LTS\nOpenJDK Runtime Environment Temurin-21.0.5+11 (build 21.0.5+11-LTS)\n": "21.0.5",
		"openjdk version \"1.8.0_392\"\n":                                                  "1.8.0_392",
		"Picked up JAVA_TOOL_OPTIONS: -Xss1m\nopenjdk version \"25.0.5\" 2025-10-21 LTS\n": "25.0.5",
	} {
		got, err := java.FromVersionOutput(out)
		if err != nil || got != want {
			t.Errorf("FromVersionOutput(%q) = %q, %v", out, got, err)
		}
	}
	if _, err := java.FromVersionOutput("bash: java: command not found"); err == nil {
		t.Error("expected an error")
	}
}
