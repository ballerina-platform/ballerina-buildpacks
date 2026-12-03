package main

import (
	"os"

	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/jre/jre"
)

func main() {
	logger := log.NewPaketoLogger(os.Stdout)
	libpak.BuildpackMain(jre.Detect, libpak.ContributableBuildFunc(jre.Build{Logger: logger}.Build))
}
