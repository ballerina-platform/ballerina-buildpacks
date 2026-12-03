// Package distribution installs the Ballerina distribution (the bal toolchain) for the build.
package distribution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/central"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/version"
)

const (
	PlanEntryBallerina = "ballerina"
	PlanEntryJRE       = "jre"
)

// Detector decides the distribution version for a Ballerina package.
type Detector struct {
	Logger  log.Logger
	Central central.Client
}

// NewDetector returns a Detector that logs to stdout and calls the public Central API.
func NewDetector() Detector {
	return Detector{Logger: log.NewPaketoLogger(os.Stdout), Central: central.New()}
}

// Detect passes for a Ballerina package and decides the distribution version once, here.
// The version and the Java release it needs travel to the build phase in the build plan,
// so the JRE buildpack installs a matching Java without resolving anything itself.
//
// A pinned version that this buildpack's manifest doesn't list is looked up in Ballerina
// Central, which gives its download location and SHA-256; both go to the build in the plan.
func (d Detector) Detect(context libcnb.DetectContext) (libcnb.DetectResult, error) {
	md, err := libpak.NewBuildModuleMetadata(context.Buildpack.Metadata)
	if err != nil {
		return libcnb.DetectResult{}, fmt.Errorf("unable to read buildpack metadata\n%w", err)
	}
	cr, err := libpak.NewConfigurationResolver(md)
	if err != nil {
		return libcnb.DetectResult{}, fmt.Errorf("unable to create configuration resolver\n%w", err)
	}

	projectPath, _ := cr.Resolve("BP_BALLERINA_PROJECT_PATH")
	dir, err := project.Dir(context.ApplicationPath, projectPath)
	if err != nil {
		return libcnb.DetectResult{}, err
	}
	if ok, err := project.Exists(dir); err != nil {
		return libcnb.DetectResult{}, err
	} else if !ok {
		d.Logger.Bodyf("SKIPPED: no %s in %s", project.BallerinaToml, dir)
		return libcnb.DetectResult{Pass: false}, nil
	}

	p, err := project.Load(dir)
	if err != nil {
		return libcnb.DetectResult{}, err
	}
	dists, err := version.FromMetadata(context.Buildpack.Metadata)
	if err != nil {
		return libcnb.DetectResult{}, err
	}
	override, _ := cr.Resolve("BP_BALLERINA_VERSION")
	offline := cr.ResolveBool("BP_BALLERINA_OFFLINE")

	var res version.Resolution
	var download *central.Distribution
	if strings.EqualFold(strings.TrimSpace(override), version.LatestOnline) {
		res, download, err = d.latestOnline(dists, offline)
	} else {
		res, err = version.Resolve(override, p, dists)
		var missing *version.NotAvailableError
		if errors.As(err, &missing) && missing.Exact {
			res, download, err = d.fromCentral(missing, dists, offline)
			res.Mismatch = missing.Mismatch
		}
	}
	if err != nil {
		return libcnb.DetectResult{}, err
	}
	if res.Mismatch != nil {
		d.Logger.Bodyf("%s", res.Mismatch)
	}

	ballerina := map[string]interface{}{
		"version": res.Distribution.Version,
		"source":  string(res.Source),
		"pinned":  res.Pinned,
		// The build passes it on to later buildpacks as version.JavaVersionEnv.
		"java-version": res.Distribution.JavaMajor(),
	}
	if download != nil {
		ballerina["location"] = download.Location
		ballerina["sha256"] = download.Hash
	}

	return libcnb.DetectResult{
		Pass: true,
		Plans: []libcnb.BuildPlan{{
			Provides: []libcnb.BuildPlanProvide{{Name: PlanEntryBallerina}},
			Requires: []libcnb.BuildPlanRequire{
				{Name: PlanEntryBallerina, Metadata: ballerina},
				// bal runs on Java, so the JRE must be there at build time.
				{Name: PlanEntryJRE, Metadata: map[string]interface{}{
					"version": res.Distribution.JavaMajor(),
					"build":   true,
				}},
			},
		}},
	}, nil
}

// fromCentral looks up an exact version that the manifest doesn't list. It returns the original
// error when Central doesn't list the version either.
func (d Detector) fromCentral(missing *version.NotAvailableError, dists []version.Distribution, offline bool) (version.Resolution, *central.Distribution, error) {
	if offline {
		return version.Resolution{}, nil, fmt.Errorf("%w. BP_BALLERINA_OFFLINE is set, so the buildpack "+
			"does not look for Ballerina %s in Ballerina Central", missing, missing.Want)
	}

	list, err := d.Central.Distributions(context.Background())
	if err != nil {
		return version.Resolution{}, nil, fmt.Errorf("%w. Looking for it in Ballerina Central failed\n%w", missing, err)
	}
	found, ok := central.Find(list, missing.Want)
	if !ok {
		return version.Resolution{}, nil, missing
	}

	dist, download, err := fromCentralEntry(found, dists)
	if err != nil {
		return version.Resolution{}, nil, err
	}
	return version.Resolution{Distribution: dist, Source: missing.Source, Pinned: true}, download, nil
}

// latestOnline picks the newest release Ballerina Central lists now. When the manifest has that
// release too, the manifest entry is used; otherwise it is downloaded as fromCentral does.
func (d Detector) latestOnline(dists []version.Distribution, offline bool) (version.Resolution, *central.Distribution, error) {
	if offline {
		return version.Resolution{}, nil, fmt.Errorf("BP_BALLERINA_VERSION=%s asks Ballerina Central for its newest "+
			"distribution, and BP_BALLERINA_OFFLINE is set. Set BP_BALLERINA_VERSION to a version, or to latest for the "+
			"newest this buildpack lists", version.LatestOnline)
	}

	list, err := d.Central.Distributions(context.Background())
	if err != nil {
		return version.Resolution{}, nil, fmt.Errorf("BP_BALLERINA_VERSION=%s needs Ballerina Central, which failed\n%w", version.LatestOnline, err)
	}
	releases := central.Releases(list, nil)
	if len(releases) == 0 {
		return version.Resolution{}, nil, fmt.Errorf("Ballerina Central lists no 2201.x release")
	}
	newest := releases[0]

	res := version.Resolution{Source: version.SourceLatestOnline, Pinned: false}
	for _, dist := range dists {
		if dist.Version == newest.Version {
			res.Distribution = dist
			return res, nil, nil
		}
	}
	dist, download, err := fromCentralEntry(newest, dists)
	if err != nil {
		return version.Resolution{}, nil, err
	}
	res.Distribution = dist
	return res, download, nil
}

// fromCentralEntry checks a distribution from Central's list and returns it with its download.
func fromCentralEntry(found central.Distribution, dists []version.Distribution) (version.Distribution, *central.Distribution, error) {
	hash, err := found.SHA256()
	if err != nil {
		return version.Distribution{}, nil, err
	}
	found.Hash = hash
	java, err := found.JavaVersion()
	if err != nil {
		return version.Distribution{}, nil, err
	}

	dist := version.Distribution{Version: found.Version, JavaVersion: java}
	if releases := version.JavaReleases(dists); !slices.Contains(releases, dist.JavaMajor()) {
		return version.Distribution{}, nil, fmt.Errorf("Ballerina %s needs Java %s, and the JRE buildpack released with "+
			"this buildpack has only Java %s. Use a newer buildpack", found.Version, dist.JavaMajor(), strings.Join(releases, ", "))
	}
	return dist, &found, nil
}
