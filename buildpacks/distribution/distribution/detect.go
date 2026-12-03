// Package distribution installs the Ballerina distribution (the bal toolchain) for the build.
package distribution

import (
	"fmt"
	"os"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/version"
)

const (
	PlanEntryBallerina = "ballerina"
	PlanEntryJRE       = "jre"
)

// Detect passes for a Ballerina package and decides the distribution version once, here.
// The version and the Java release it needs travel to the build phase in the build plan,
// so the JRE buildpack installs a matching Java without resolving anything itself.
func Detect(context libcnb.DetectContext) (libcnb.DetectResult, error) {
	logger := log.NewPaketoLogger(os.Stdout)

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
		logger.Bodyf("SKIPPED: no %s in %s", project.BallerinaToml, dir)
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
	res, err := version.Resolve(override, p, dists)
	if err != nil {
		return libcnb.DetectResult{}, err
	}
	if res.Mismatch != nil {
		logger.Bodyf("%s", res.Mismatch)
	}

	return libcnb.DetectResult{
		Pass: true,
		Plans: []libcnb.BuildPlan{{
			Provides: []libcnb.BuildPlanProvide{{Name: PlanEntryBallerina}},
			Requires: []libcnb.BuildPlanRequire{
				{Name: PlanEntryBallerina, Metadata: map[string]interface{}{
					"version": res.Distribution.Version,
					"source":  string(res.Source),
					"pinned":  res.Pinned,
				}},
				// bal runs on Java, so the JRE must be there at build time.
				{Name: PlanEntryJRE, Metadata: map[string]interface{}{
					"version": res.Distribution.JavaMajor(),
					"build":   true,
				}},
			},
		}},
	}, nil
}
