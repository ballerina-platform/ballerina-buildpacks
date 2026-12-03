// Package version decides which Ballerina distribution a build uses and which Java it needs.
package version

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/Masterminds/semver/v3"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
)

// MetadataKey is the buildpack.toml table, [[metadata.ballerina-distributions]], that lists
// each distribution the buildpack can install with the Java version Central declares for it.
// tools/manifest-gen writes it.
const MetadataKey = "ballerina-distributions"

// Build environment variables the distribution layer sets for later buildpacks.
const (
	// VersionEnv is the distribution version, e.g. 2201.13.7.
	VersionEnv = "BALLERINA_VERSION"

	// JavaVersionEnv is the Java feature release the distribution needs, e.g. 21.
	JavaVersionEnv = "BALLERINA_JAVA_VERSION"
)

// Latest is the BP_BALLERINA_VERSION value that asks for the newest distribution in the manifest.
const Latest = "latest"

// LatestOnline is the BP_BALLERINA_VERSION value that asks for the newest distribution Ballerina
// Central has when the build runs. Resolve doesn't handle it, because it needs Central.
const LatestOnline = "latest-online"

// Distribution is one entry of [[metadata.ballerina-distributions]].
type Distribution struct {
	Version string `toml:"version"`

	// JavaVersion is the JRE Central declares for this distribution, e.g. "21.0.5+11".
	JavaVersion string `toml:"java-version"`
}

// JavaMajor returns the Java feature release, e.g. "21".
func (d Distribution) JavaMajor() string {
	major, _, _ := strings.Cut(d.JavaVersion, ".")
	major, _, _ = strings.Cut(major, "+")
	return major
}

// Source says where the chosen version came from, for logging.
type Source string

const (
	SourceEnv          Source = "BP_BALLERINA_VERSION"
	SourceBallerina    Source = "Ballerina.toml [package].distribution"
	SourceDependencies Source = "Dependencies.toml [ballerina].distribution-version"
	SourceLatest       Source = "the newest distribution in this buildpack"
	SourceLatestOnline Source = "BP_BALLERINA_VERSION=latest-online"
)

// Resolution is the outcome of Resolve.
type Resolution struct {
	Distribution Distribution
	Source       Source

	// Pinned is false when no input named a version and the newest one was picked.
	Pinned bool

	// Mismatch is set when Dependencies.toml and Ballerina.toml name different distributions.
	// The Dependencies.toml one is used.
	Mismatch *Mismatch
}

// Mismatch records the two versions when the project files disagree.
type Mismatch struct {
	Dependencies string
	Ballerina    string
}

func (m Mismatch) String() string {
	return fmt.Sprintf("%s is %s and %s is %s; using %s", SourceDependencies, m.Dependencies,
		SourceBallerina, m.Ballerina, m.Dependencies)
}

// FromMetadata reads [[metadata.ballerina-distributions]] from a buildpack's metadata.
func FromMetadata(metadata map[string]interface{}) ([]Distribution, error) {
	raw, ok := metadata[MetadataKey]
	if !ok {
		return nil, fmt.Errorf("buildpack.toml has no [[metadata.%s]] table", MetadataKey)
	}

	// Round-trip through TOML so the table decodes with the same rules as the file.
	buf := &bytes.Buffer{}
	if err := toml.NewEncoder(buf).Encode(map[string]interface{}{"d": raw}); err != nil {
		return nil, fmt.Errorf("unable to encode [[metadata.%s]]\n%w", MetadataKey, err)
	}
	var out struct {
		D []Distribution `toml:"d"`
	}
	if _, err := toml.Decode(buf.String(), &out); err != nil {
		return nil, fmt.Errorf("unable to decode [[metadata.%s]]\n%w", MetadataKey, err)
	}
	if len(out.D) == 0 {
		return nil, fmt.Errorf("[[metadata.%s]] is empty", MetadataKey)
	}
	return out.D, nil
}

// Resolve picks the distribution for a project. The first of these that is set wins:
// override (BP_BALLERINA_VERSION), Dependencies.toml, Ballerina.toml, then the newest available.
// Dependencies.toml comes first because bal rewrites it on every build, while Ballerina.toml's
// distribution is written once by bal new and can be stale. Versions from the project files must
// match a distribution exactly; the override may also be "latest" or a semver constraint such
// as "2201.13.*".
func Resolve(override string, p project.Project, available []Distribution) (Resolution, error) {
	sorted, err := sortDescending(available)
	if err != nil {
		return Resolution{}, err
	}

	if override = strings.TrimSpace(override); override != "" {
		if strings.EqualFold(override, Latest) {
			return Resolution{Distribution: sorted[0], Source: SourceEnv, Pinned: false}, nil
		}
		if strings.EqualFold(override, LatestOnline) {
			return Resolution{}, fmt.Errorf("BP_BALLERINA_VERSION=%s needs Ballerina Central", LatestOnline)
		}
		c, err := semver.NewConstraint(override)
		if err != nil {
			return Resolution{}, fmt.Errorf("BP_BALLERINA_VERSION %q is not a version or constraint\n%w", override, err)
		}
		for _, d := range sorted {
			if c.Check(semver.MustParse(d.Version)) {
				return Resolution{Distribution: d, Source: SourceEnv, Pinned: true}, nil
			}
		}
		_, exactErr := semver.StrictNewVersion(override)
		return Resolution{}, notAvailable(override, SourceEnv, exactErr == nil, sorted)
	}

	for _, pin := range []struct {
		value  string
		source Source
	}{
		{p.DependenciesDistribution, SourceDependencies},
		{p.Distribution, SourceBallerina},
	} {
		if pin.value == "" {
			continue
		}
		want, err := semver.NewVersion(pin.value)
		if err != nil {
			return Resolution{}, fmt.Errorf("%s %q is not a valid version\n%w", pin.source, pin.value, err)
		}
		for _, d := range sorted {
			if semver.MustParse(d.Version).Equal(want) {
				return Resolution{Distribution: d, Source: pin.source, Pinned: true, Mismatch: mismatch(p)}, nil
			}
		}
		err = notAvailable(pin.value, pin.source, true, sorted)
		err.(*NotAvailableError).Mismatch = mismatch(p)
		return Resolution{}, err
	}

	return Resolution{Distribution: sorted[0], Source: SourceLatest, Pinned: false}, nil
}

// mismatch reports whether both project files name a version and the versions differ.
func mismatch(p project.Project) *Mismatch {
	if p.DependenciesDistribution == "" || p.Distribution == "" {
		return nil
	}
	if p.DependenciesDistribution == p.Distribution {
		return nil
	}
	a, errA := semver.NewVersion(p.DependenciesDistribution)
	b, errB := semver.NewVersion(p.Distribution)
	if errA == nil && errB == nil && a.Equal(b) {
		return nil
	}
	return &Mismatch{Dependencies: p.DependenciesDistribution, Ballerina: p.Distribution}
}

func sortDescending(available []Distribution) ([]Distribution, error) {
	if len(available) == 0 {
		return nil, fmt.Errorf("this buildpack lists no Ballerina distributions")
	}
	sorted := make([]Distribution, len(available))
	copy(sorted, available)
	for _, d := range sorted {
		if _, err := semver.NewVersion(d.Version); err != nil {
			return nil, fmt.Errorf("distribution version %q in buildpack.toml is invalid\n%w", d.Version, err)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		return semver.MustParse(sorted[i].Version).GreaterThan(semver.MustParse(sorted[j].Version))
	})
	return sorted, nil
}

// NotAvailableError says that the version asked for isn't in the manifest.
type NotAvailableError struct {
	// Want is the version or constraint asked for, and Source where it came from.
	Want   string
	Source Source

	// Exact is true when Want names a single version (2201.13.3) rather than a constraint
	// (2201.13.*). Only an exact version can be looked up elsewhere.
	Exact bool

	// Oldest and Newest give the range the manifest has.
	Oldest, Newest string

	// Mismatch is set as in Resolution, so a version found elsewhere can still be reported.
	Mismatch *Mismatch
}

func (e *NotAvailableError) Error() string {
	return fmt.Sprintf("%s asks for Ballerina %s, which this buildpack version does not include "+
		"(it has %s to %s). Use a newer buildpack, or set BP_BALLERINA_VERSION to an available version",
		e.Source, e.Want, e.Oldest, e.Newest)
}

func notAvailable(want string, source Source, exact bool, sorted []Distribution) error {
	return &NotAvailableError{Want: want, Source: source, Exact: exact,
		Oldest: sorted[len(sorted)-1].Version, Newest: sorted[0].Version}
}

// JavaReleases returns the Java feature releases the distributions need, in ascending order.
// tools/manifest-gen adds a JRE to the jre buildpack for exactly these releases, so they are also
// the releases that buildpack can install.
func JavaReleases(available []Distribution) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range available {
		if m := d.JavaMajor(); m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, errA := strconv.Atoi(out[i])
		b, errB := strconv.Atoi(out[j])
		if errA != nil || errB != nil {
			return out[i] < out[j]
		}
		return a < b
	})
	return out
}
