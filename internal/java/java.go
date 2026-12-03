// Package java parses and compares Java version strings.
package java

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Major returns the feature release of a Java version: 21 for "21", "21.0.5+11" or "21-ea", and
// 8 for the old "1.8.0_392" form.
func Major(v string) (int, error) {
	v = strings.TrimSpace(v)
	if rest, ok := strings.CutPrefix(v, "1."); ok {
		v = rest
	}
	end := strings.IndexFunc(v, func(r rune) bool { return r < '0' || r > '9' })
	if end == 0 {
		return 0, fmt.Errorf("%q is not a Java version", v)
	}
	if end > 0 {
		v = v[:end]
	}
	return strconv.Atoi(v)
}

// Compare compares two Java versions of the form major.minor.security[.patch][+build], such as
// 21.0.5+11 or 11.0.33.1+1, and returns -1, 0 or 1. Missing parts count as 0. A build number
// that isn't a plain number, such as Adoptium's "100000002.0.LTS", is compared by its leading
// number.
//
// Adoptium's semver form, which the JRE manifest uses, moves the patch into the build as
// patch*100000000+build, so 11.0.33+100000001 is read as 11.0.33.1+1 and the two forms compare
// equal.
func Compare(a, b string) (int, error) {
	pa, err := parts(a)
	if err != nil {
		return 0, err
	}
	pb, err := parts(b)
	if err != nil {
		return 0, err
	}
	for i := range pa {
		switch {
		case pa[i] < pb[i]:
			return -1, nil
		case pa[i] > pb[i]:
			return 1, nil
		}
	}
	return 0, nil
}

// patchInBuild is the factor Adoptium's semver form multiplies the patch by in the build number.
const patchInBuild = 100000000

// parts returns major, minor, security, patch and build.
func parts(v string) ([5]int, error) {
	var out [5]int
	feature, build, _ := strings.Cut(strings.TrimSpace(v), "+")
	nums := strings.Split(feature, ".")
	if len(nums) > 4 || feature == "" {
		return out, fmt.Errorf("%q is not a Java version", v)
	}
	for i, n := range nums {
		x, err := strconv.Atoi(n)
		if err != nil {
			return out, fmt.Errorf("%q is not a Java version", v)
		}
		out[i] = x
	}
	if build != "" {
		lead, _, _ := strings.Cut(build, ".")
		x, err := strconv.Atoi(lead)
		if err != nil {
			return out, fmt.Errorf("%q has an invalid build number", v)
		}
		out[4] = x
	}
	if out[3] == 0 && out[4] >= patchInBuild {
		out[3], out[4] = out[4]/patchInBuild, out[4]%patchInBuild
	}
	return out, nil
}

var versionOutput = regexp.MustCompile(`version "([^"]+)"`)

// FromVersionOutput returns the version that `java -version` prints, e.g. "21.0.5" from
// `openjdk version "21.0.5" 2024-10-15 LTS`.
func FromVersionOutput(out string) (string, error) {
	m := versionOutput.FindStringSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("unable to find a version in the output of java -version: %q", strings.TrimSpace(out))
	}
	return m[1], nil
}
