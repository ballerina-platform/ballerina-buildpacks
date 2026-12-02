// Package jre provides a Temurin JRE to the builds and images of Ballerina applications.
package jre

import (
	"github.com/buildpacks/libcnb/v2"
)

// PlanEntry is the build plan name this buildpack provides. It matches the name Paketo's JVM
// providers use, so one of them can stand in for this buildpack.
const PlanEntry = "jre"

// Detect always passes. The buildpack only takes part when another buildpack requires a JRE.
func Detect(libcnb.DetectContext) (libcnb.DetectResult, error) {
	return libcnb.DetectResult{
		Pass:  true,
		Plans: []libcnb.BuildPlan{{Provides: []libcnb.BuildPlanProvide{{Name: PlanEntry}}}},
	}, nil
}
