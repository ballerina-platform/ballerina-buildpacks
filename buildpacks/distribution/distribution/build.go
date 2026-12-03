package distribution

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/crush"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/central"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/sbom"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/version"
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
	if source == string(version.SourceLatestOnline) {
		b.Logger.Headerf("WARNING: %s picked Ballerina %s, the newest distribution in Ballerina Central now. "+
			"This build isn't reproducible: the same source can get a different distribution later. "+
			"Pin a version to avoid that.", version.SourceLatestOnline, v)
	} else if pinned, _ := entry.Metadata["pinned"].(bool); !pinned {
		b.Logger.Header("WARNING: the Ballerina version is not pinned, so a newer buildpack may build this app with a newer distribution. " +
			"Commit Dependencies.toml, set [package].distribution in Ballerina.toml, or set BP_BALLERINA_VERSION to pin it.")
	}

	var dep libpak.BuildModuleDependency
	if location, _ := entry.Metadata["location"].(string); location != "" {
		sha256, _ := entry.Metadata["sha256"].(string)
		if dep, err = CentralDependency(v, location, sha256); err != nil {
			return nil, err
		}
		b.Logger.Headerf("Ballerina %s isn't in this buildpack's list; downloading it from the location Ballerina Central gives: %s", v, location)
	} else {
		md, err := libpak.NewBuildModuleMetadata(context.Buildpack.Metadata)
		if err != nil {
			return nil, fmt.Errorf("unable to read buildpack metadata\n%w", err)
		}
		dr, err := libpak.NewDependencyResolver(md, context.StackID) //nolint:staticcheck // stack ID is empty on API 0.10, which matches every entry
		if err != nil {
			return nil, fmt.Errorf("unable to create dependency resolver\n%w", err)
		}
		if dep, err = dr.Resolve("ballerina", v); err != nil {
			return nil, fmt.Errorf("unable to find Ballerina %s in this buildpack\n%w", v, err)
		}
	}

	dc, err := libpak.NewDependencyCache(context.Buildpack.Info.ID, context.Buildpack.Info.Version, context.Buildpack.Path, context.Platform.Bindings, b.Logger)
	if err != nil {
		return nil, fmt.Errorf("unable to create dependency cache\n%w", err)
	}

	javaVersion, _ := entry.Metadata["java-version"].(string)
	tool := sbom.Tool{Name: context.Buildpack.Info.ID, Version: context.Buildpack.Info.Version}
	return []libpak.Contributable{NewDistribution(dep, dc, javaVersion, tool, b.Logger)}, nil
}

// CentralDependency describes a distribution that Ballerina Central listed at detect, in the same
// form tools/manifest-gen writes manifest entries, so the download is checksum-verified, goes
// through the same mirrors and gets the same SBOM entry.
func CentralDependency(v, location, sha256 string) (libpak.BuildModuleDependency, error) {
	hash, err := central.Distribution{Version: v, Hash: sha256}.SHA256()
	if err != nil {
		return libpak.BuildModuleDependency{}, err
	}
	u, err := url.Parse(location)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return libpak.BuildModuleDependency{}, fmt.Errorf("Ballerina Central gave %q as the location of Ballerina %s; expected an https URL", location, v)
	}
	return libpak.BuildModuleDependency{
		ID:       "ballerina",
		Name:     "Ballerina",
		Version:  v,
		URI:      location,
		Checksum: libpak.Checksum("sha256:" + hash),
		PURLS:    []string{"pkg:generic/ballerina@" + v},
		CPEs:     []string{fmt.Sprintf("cpe:2.3:a:ballerina:ballerina:%s:*:*:*:*:*:*:*", v)},
		Licenses: []libpak.BuildModuleDependencyLicense{{
			Type: "Apache-2.0",
			URI:  "https://github.com/ballerina-platform/ballerina-lang/blob/master/LICENSE",
		}},
	}, nil
}

// Distribution contributes the bal toolchain as a build-only, cached layer. It never reaches
// the application image.
type Distribution struct {
	LayerContributor libpak.DependencyLayerContributor
	JavaVersion      string
	SBOMTool         sbom.Tool
	Logger           log.Logger
}

func NewDistribution(dependency libpak.BuildModuleDependency, cache libpak.DependencyCache, javaVersion string, tool sbom.Tool, logger log.Logger) Distribution {
	contributor := libpak.NewDependencyLayerContributor(dependency, cache, libcnb.LayerTypes{Build: true, Cache: true}, logger)
	return Distribution{LayerContributor: contributor, JavaVersion: javaVersion, SBOMTool: tool, Logger: logger}
}

func (d Distribution) Contribute(layer *libcnb.Layer) error {
	if err := d.contribute(layer); err != nil {
		return err
	}
	SetBuildEnvironment(layer, d.LayerContributor.Dependency.Version, d.JavaVersion)
	// libpak writes the Syft SBOM; this adds CycloneDX, on every build, including when the
	// cached layer is reused. The layer is build-only, so the SBOM is part of the build SBOM.
	return sbom.WriteLayer(*layer, sbom.ForDependency(d.LayerContributor.Dependency, d.SBOMTool))
}

// SetBuildEnvironment tells later buildpacks which distribution was installed and which Java
// release it needs. It runs on every build, including when the cached layer is reused.
func SetBuildEnvironment(layer *libcnb.Layer, ballerinaVersion, javaVersion string) {
	layer.BuildEnvironment.Override(version.VersionEnv, ballerinaVersion)
	if javaVersion != "" {
		layer.BuildEnvironment.Override(version.JavaVersionEnv, javaVersion)
	}
}

func (d Distribution) contribute(layer *libcnb.Layer) error {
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
