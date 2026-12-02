// Package build compiles a Ballerina package with bal build and makes the executable JAR the
// image's start command.
package build

import (
	"fmt"
	"os"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
)

const (
	PlanEntryBallerina = "ballerina"
	PlanEntryJRE       = "jre"
)

// Detect passes for a Ballerina package. It needs bal to build and a JRE in the image.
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

	return libcnb.DetectResult{
		Pass: true,
		Plans: []libcnb.BuildPlan{{
			Requires: []libcnb.BuildPlanRequire{
				{Name: PlanEntryBallerina},
				{Name: PlanEntryJRE, Metadata: map[string]interface{}{"launch": true}},
			},
		}},
	}, nil
}
