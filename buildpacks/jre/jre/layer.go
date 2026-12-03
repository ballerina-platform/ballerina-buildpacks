package jre

import (
	"fmt"
	"os"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/crush"
	"github.com/paketo-buildpacks/libpak/v2/log"
)

// JRE contributes the JRE layer. Its bin directory ends up on PATH for later buildpacks
// (when the layer is a build layer) and at runtime (when it is a launch layer).
type JRE struct {
	LayerContributor libpak.DependencyLayerContributor
	Logger           log.Logger
}

func NewJRE(dependency libpak.BuildModuleDependency, cache libpak.DependencyCache, types libcnb.LayerTypes, logger log.Logger) JRE {
	contributor := libpak.NewDependencyLayerContributor(dependency, cache, types, logger)
	return JRE{LayerContributor: contributor, Logger: logger}
}

func (j JRE) Contribute(layer *libcnb.Layer) error {
	return j.LayerContributor.Contribute(layer, func(layer *libcnb.Layer, artifact *os.File) error {
		j.Logger.Bodyf("Expanding to %s", layer.Path)
		if err := crush.Extract(artifact, layer.Path, 1); err != nil {
			return fmt.Errorf("unable to expand %s\n%w", j.LayerContributor.Dependency.Name, err)
		}

		types := j.LayerContributor.ExpectedTypes
		if types.Build {
			layer.BuildEnvironment.Default("JAVA_HOME", layer.Path)
		}
		if types.Launch {
			layer.LaunchEnvironment.Default("JAVA_HOME", layer.Path)
		}
		return nil
	})
}

func (j JRE) Name() string {
	return j.LayerContributor.LayerName()
}
