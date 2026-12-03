package jre

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/crush"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/cacerts"
)

// JRE contributes the JRE layer. Its bin directory ends up on PATH for later buildpacks
// (when the layer is a build layer) and at runtime (when it is a launch layer).
type JRE struct {
	LayerContributor libpak.DependencyLayerContributor
	Certificates     []cacerts.Certificate
	Logger           log.Logger
}

// NewJRE returns the JRE layer contributor. CA certificates are imported into the JRE's
// truststore, and their digest is part of the layer metadata, so the cached layer is rebuilt
// when the certificates change.
func NewJRE(dependency libpak.BuildModuleDependency, cache libpak.DependencyCache, types libcnb.LayerTypes, certs []cacerts.Certificate, logger log.Logger) JRE {
	contributor := libpak.NewDependencyLayerContributor(dependency, cache, types, logger)
	if len(certs) > 0 {
		md := dependency.GetMetadata()
		contributor.ExpectedMetadata = map[string]interface{}{
			"id":              md.ID,
			"name":            md.Name,
			"version":         md.Version,
			"checksum":        md.Checksum,
			"ca-certificates": cacerts.Digest(certs),
		}
	}
	return JRE{LayerContributor: contributor, Certificates: certs, Logger: logger}
}

// TruststorePath returns the truststore of a JRE or JDK (Java 9 and later).
func TruststorePath(javaHome string) string {
	return filepath.Join(javaHome, "lib", "security", "cacerts")
}

func (j JRE) Contribute(layer *libcnb.Layer) error {
	return j.LayerContributor.Contribute(layer, func(layer *libcnb.Layer, artifact *os.File) error {
		j.Logger.Bodyf("Expanding to %s", layer.Path)
		if err := crush.Extract(artifact, layer.Path, 1); err != nil {
			return fmt.Errorf("unable to expand %s\n%w", j.LayerContributor.Dependency.Name, err)
		}

		if len(j.Certificates) > 0 {
			j.Logger.Bodyf("Adding %d CA certificate(s) to the truststore", len(j.Certificates))
			if err := cacerts.Import(TruststorePath(layer.Path), j.Certificates); err != nil {
				return err
			}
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
