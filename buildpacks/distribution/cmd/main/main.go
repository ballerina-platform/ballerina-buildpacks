package main

import (
	"os"

	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/distribution/distribution"
)

func main() {
	logger := log.NewPaketoLogger(os.Stdout)
	libpak.BuildpackMain(distribution.NewDetector().Detect, libpak.ContributableBuildFunc(distribution.Build{Logger: logger}.Build))
}
