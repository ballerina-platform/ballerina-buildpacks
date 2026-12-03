package distribution

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/crush"
	"github.com/paketo-buildpacks/libpak/v2/log"
)

// Build installs the distribution chosen during detect.
type Build struct {
	Logger log.Logger
}

func (b Build) Build(context libcnb.BuildContext, _ *libcnb.BuildResult) ([]libpak.Contributable, error) {
	pr := libpak.PlanEntryResolver{Plan: context.Plan}
	entry, ok, err := pr.Resolve(PlanEntryBallerina)
	if err != nil {
		return nil, fmt.Errorf("unable to resolve %s plan entry\n%w", PlanEntryBallerina, err)
	}
	if !ok {
		return nil, nil
	}
	b.Logger.Title(context.Buildpack.Info.Name, context.Buildpack.Info.Version, context.Buildpack.Info.Homepage)

	v, _ := entry.Metadata["version"].(string)
	if v == "" {
		return nil, fmt.Errorf("the %s plan entry carries no version", PlanEntryBallerina)
	}
	source, _ := entry.Metadata["source"].(string)
	b.Logger.Headerf("Ballerina %s, from %s", v, source)
	if pinned, _ := entry.Metadata["pinned"].(bool); !pinned {
		b.Logger.Header("WARNING: the Ballerina version is not pinned, so a newer buildpack may build this app with a newer distribution. " +
			"Commit Dependencies.toml, set [package].distribution in Ballerina.toml, or set BP_BALLERINA_VERSION to pin it.")
	}

	md, err := libpak.NewBuildModuleMetadata(context.Buildpack.Metadata)
	if err != nil {
		return nil, fmt.Errorf("unable to read buildpack metadata\n%w", err)
	}
	dr, err := libpak.NewDependencyResolver(md, context.StackID) //nolint:staticcheck // stack ID is empty on API 0.10, which matches every entry
	if err != nil {
		return nil, fmt.Errorf("unable to create dependency resolver\n%w", err)
	}
	dep, err := dr.Resolve("ballerina", v)
	if err != nil {
		return nil, fmt.Errorf("unable to find Ballerina %s in this buildpack\n%w", v, err)
	}

	dc, err := libpak.NewDependencyCache(context.Buildpack.Info.ID, context.Buildpack.Info.Version, context.Buildpack.Path, context.Platform.Bindings, b.Logger)
	if err != nil {
		return nil, fmt.Errorf("unable to create dependency cache\n%w", err)
	}

	return []libpak.Contributable{NewDistribution(dep, dc, b.Logger)}, nil
}

// Distribution contributes the bal toolchain as a build-only, cached layer. It never reaches
// the application image.
type Distribution struct {
	LayerContributor libpak.DependencyLayerContributor
	Logger           log.Logger
}

func NewDistribution(dependency libpak.BuildModuleDependency, cache libpak.DependencyCache, logger log.Logger) Distribution {
	contributor := libpak.NewDependencyLayerContributor(dependency, cache, libcnb.LayerTypes{Build: true, Cache: true}, logger)
	return Distribution{LayerContributor: contributor, Logger: logger}
}

func (d Distribution) Contribute(layer *libcnb.Layer) error {
	return d.LayerContributor.Contribute(layer, func(layer *libcnb.Layer, artifact *os.File) error {
		d.Logger.Bodyf("Expanding to %s", layer.Path)
		if err := crush.Extract(artifact, layer.Path, 1); err != nil {
			return fmt.Errorf("unable to expand Ballerina\n%w", err)
		}

		// The launchers must be executable whether or not the zip recorded file modes.
		launchers, err := filepath.Glob(filepath.Join(layer.Path, "distributions", "*", "bin", "*"))
		if err != nil {
			return err
		}
		for _, f := range append(launchers, filepath.Join(layer.Path, "bin", "bal")) {
			if err := os.Chmod(f, 0o755); err != nil {
				return fmt.Errorf("unable to make %s executable\n%w", f, err)
			}
		}
		// <layer>/bin is put on PATH for later buildpacks, which makes bal available.
		return nil
	})
}

func (d Distribution) Name() string {
	return d.LayerContributor.LayerName()
}
