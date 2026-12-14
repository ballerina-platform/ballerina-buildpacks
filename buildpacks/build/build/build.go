package build

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	cdx "github.com/CycloneDX/cyclonedx-go"
	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/effect"
	"github.com/paketo-buildpacks/libpak/v2/log"
	"github.com/paketo-buildpacks/libpak/v2/sherpa"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/java"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/sbom"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/version"
)

const (
	// SettingsBindingType is the service binding type whose Settings.toml is used during
	// bal build, e.g. for a Central access token, proxy settings or custom repositories.
	SettingsBindingType = "ballerina-settings"

	// BuildOutputEnv tells later buildpacks where a copy of target/ is.
	BuildOutputEnv = "BALLERINA_BUILD_OUTPUT_DIR"

	// BallerinaHomeEnv moves bal's user home (normally ~/.ballerina). bal rejects a symlinked
	// ~/.ballerina, so this is how the cache layer becomes its home.
	BallerinaHomeEnv = "BALLERINA_HOME_DIR"
)

// Build runs bal build and contributes the executable JAR.
type Build struct {
	Logger   log.Logger
	Executor effect.Executor
}

func (b Build) Build(context libcnb.BuildContext) (libcnb.BuildResult, error) {
	result := libcnb.NewBuildResult()
	b.Logger.Title(context.Buildpack.Info.Name, context.Buildpack.Info.Version, context.Buildpack.Info.Homepage)

	md, err := libpak.NewBuildModuleMetadata(context.Buildpack.Metadata)
	if err != nil {
		return result, fmt.Errorf("unable to read buildpack metadata\n%w", err)
	}
	cr, err := libpak.NewConfigurationResolver(md)
	if err != nil {
		return result, fmt.Errorf("unable to create configuration resolver\n%w", err)
	}
	cr.LogConfiguration(b.Logger)

	projectPath, _ := cr.Resolve("BP_BALLERINA_PROJECT_PATH")
	dir, err := project.Dir(context.ApplicationPath, projectPath)
	if err != nil {
		return result, err
	}
	p, err := project.Load(dir)
	if err != nil {
		return result, err
	}

	extra, _ := cr.Resolve("BP_BALLERINA_BUILD_ARGS")
	opts := Options{
		Sticky:        cr.ResolveBool("BP_BALLERINA_STICKY"),
		Offline:       cr.ResolveBool("BP_BALLERINA_OFFLINE"),
		ExtraArgs:     extra,
		ExtensionArgs: os.Getenv(ExtraBuildArgsEnv),
	}
	args, err := Args(opts)
	if err != nil {
		return result, err
	}

	include, _ := cr.Resolve("BP_BALLERINA_INCLUDE_FILES")
	if _, err := parsePatterns(include); err != nil {
		return result, err
	}

	cloud, err := project.LoadCloud(dir)
	if err != nil {
		return result, err
	}
	var copies []CloudFile
	if cloud != nil {
		for _, n := range CloudNotes(cloud.Keys) {
			if n.Warning {
				b.Logger.Headerf("WARNING: %s", n.Message)
			} else {
				b.Logger.Header(n.Message)
			}
		}
		if copies, err = ResolveCloudFiles(context.ApplicationPath, dir, cloud.CopyFiles); err != nil {
			return result, err
		}
	}

	cache, err := b.centralCache(context)
	if err != nil {
		return result, err
	}
	result.Layers = append(result.Layers, cache)

	settings, err := b.writeSettings(context.Platform.Bindings, cache.Path)
	if err != nil {
		return result, err
	}
	if settings != "" {
		defer os.Remove(settings)
	}

	if required := os.Getenv(version.JavaVersionEnv); required != "" {
		if err := b.checkJava(required); err != nil {
			return result, err
		}
	}

	if p.Cloud != "" {
		// bal still runs code-to-cloud and generates its artifacts, then reports an error when it
		// cannot find docker. The build continues, and the image comes from this buildpack.
		b.Logger.Headerf("NOTE: Ballerina.toml sets [build-options] cloud = %q. bal will report that it cannot run docker; "+
			"that is expected here, because this buildpack builds the image instead", p.Cloud)
	}

	if cr.ResolveBool("BP_BALLERINA_RUN_TESTS") {
		if err := b.bal(TestArgs(opts), dir, cache.Path); err != nil {
			return result, fmt.Errorf("bal test failed, so the image was not built. Tests run because "+
				"BP_BALLERINA_RUN_TESTS is true; fix the failing tests, or set it to false to skip them\n%w", err)
		}
	}

	if err := b.bal(args, dir, cache.Path); err != nil {
		return result, fmt.Errorf("bal build failed\n%w", err)
	}

	jar, err := executableJAR(dir)
	if err != nil {
		return result, err
	}

	output, err := b.buildOutput(context, filepath.Join(dir, "target"))
	if err != nil {
		return result, err
	}
	result.Layers = append(result.Layers, output)

	app, process, err := b.app(context, jar)
	if err != nil {
		return result, err
	}
	result.Layers = append(result.Layers, app)
	result.Processes = append(result.Processes, process)

	tool := sbom.Tool{Name: context.Buildpack.Info.ID, Version: context.Buildpack.Info.Version}
	if err := b.appSBOM(app, dir, tool); err != nil {
		return result, err
	}

	if len(copies) > 0 {
		files, err := b.cloudFiles(context, copies)
		if err != nil {
			return result, err
		}
		result.Layers = append(result.Layers, files)
	}

	result.Labels = append(result.Labels,
		libcnb.Label{Key: "io.ballerina.package.org", Value: p.Org},
		libcnb.Label{Key: "io.ballerina.package.name", Value: p.Name},
		libcnb.Label{Key: "io.ballerina.package.version", Value: p.Version},
	)

	// The image runs the JAR from the app layer, so the source has no reason to ship, apart from
	// the files BP_BALLERINA_INCLUDE_FILES asks for.
	if err := b.replaceSource(context.ApplicationPath, dir, include); err != nil {
		return result, err
	}

	return result, nil
}

// bal runs bal in the package directory, with the Central cache layer as its home.
func (b Build) bal(args []string, dir, home string) error {
	b.Logger.Headerf("Running bal %s", strings.Join(args, " "))
	return b.Executor.Execute(effect.Execution{
		Command: "bal",
		Args:    args,
		Dir:     dir,
		Env:     append(os.Environ(), BallerinaHomeEnv+"="+home),
		Stdout:  b.Logger.BodyWriter(),
		Stderr:  b.Logger.BodyWriter(),
	})
}

// checkJava fails when the java on PATH is older than the release the distribution needs. The
// ballerina/jre buildpack installs that release, but a JRE buildpack from another vendor picks its
// release from BP_JVM_VERSION, whatever the distribution needs.
func (b Build) checkJava(required string) error {
	need, err := java.Major(required)
	if err != nil {
		return fmt.Errorf("%s=%s is not a Java release\n%w", version.JavaVersionEnv, required, err)
	}
	out := &bytes.Buffer{}
	if err := b.Executor.Execute(effect.Execution{
		Command: "java",
		Args:    []string{"-version"},
		Stdout:  out,
		Stderr:  out,
	}); err != nil {
		return fmt.Errorf("unable to run java -version; this Ballerina distribution needs Java %d to build\n%w", need, err)
	}
	v, err := java.FromVersionOutput(out.String())
	if err != nil {
		return err
	}
	have, err := java.Major(v)
	if err != nil {
		return err
	}
	if have < need {
		return fmt.Errorf("the JRE for this build is Java %s, and this Ballerina distribution needs Java %d. "+
			"A JRE buildpack from another vendor installs the release BP_JVM_VERSION names, so set BP_JVM_VERSION=%d", v, need, need)
	}
	return nil
}

// appSBOM writes the app layer's CycloneDX SBOM: the package and the Ballerina packages it depends
// on, from Dependencies.toml as bal build left it. Test-only packages aren't in the JAR, so they
// are left out.
func (b Build) appSBOM(app libcnb.Layer, dir string, tool sbom.Tool) error {
	built, err := project.Load(dir)
	if err != nil {
		return err
	}
	application := sbom.BallerinaPackage(built.Org, built.Name, built.Version)
	application.Type = cdx.ComponentTypeApplication

	var packages []cdx.Component
	for _, p := range built.Packages {
		if p.TestOnly() || (p.Org == built.Org && p.Name == built.Name) {
			continue
		}
		packages = append(packages, sbom.BallerinaPackage(p.Org, p.Name, p.Version))
	}
	b.Logger.Bodyf("Listing %d Ballerina package(s) in the application SBOM", len(packages))
	return sbom.WriteLayer(app, sbom.ForApplication(application, packages, tool))
}

// replaceSource empties the application directory, then puts back the included files at their
// paths relative to the package. The application directory is the process's working directory,
// so paths such as ./resources/x resolve as they do when running bal from the package.
func (b Build) replaceSource(appDir, pkgDir, patterns string) error {
	included, err := IncludeFiles(pkgDir, patterns)
	if err != nil {
		return err
	}
	for _, p := range included.Unmatched {
		b.Logger.Headerf("WARNING: BP_BALLERINA_INCLUDE_FILES pattern %q matched no files", p)
	}
	for _, f := range included.Skipped {
		b.Logger.Headerf("WARNING: not including %s; it often holds secrets, so provide it at runtime with BAL_CONFIG_FILES", f)
	}

	staging, err := os.MkdirTemp("", "ballerina-include-")
	if err != nil {
		return fmt.Errorf("unable to create staging directory\n%w", err)
	}
	defer os.RemoveAll(staging)
	for _, f := range included.Files {
		if err := sherpa.CopyFileFrom(filepath.Join(pkgDir, f), filepath.Join(staging, f)); err != nil {
			return fmt.Errorf("unable to stage %s\n%w", f, err)
		}
	}

	b.Logger.Header("Removing source code from the application directory")
	if err := clearDir(appDir); err != nil {
		return fmt.Errorf("unable to remove source code\n%w", err)
	}

	if len(included.Files) == 0 {
		return nil
	}
	b.Logger.Headerf("Keeping %d file(s) from BP_BALLERINA_INCLUDE_FILES", len(included.Files))
	for _, f := range included.Files {
		b.Logger.Bodyf("%s", f)
		if err := sherpa.CopyFileFrom(filepath.Join(staging, f), filepath.Join(appDir, f)); err != nil {
			return fmt.Errorf("unable to restore %s\n%w", f, err)
		}
	}
	return nil
}

// centralCache returns the layer that keeps Ballerina Central packages between builds. bal uses
// it as its user home, so its repositories are read from and written to the layer.
func (b Build) centralCache(context libcnb.BuildContext) (libcnb.Layer, error) {
	layer, err := context.Layers.Layer("central-cache")
	if err != nil {
		return libcnb.Layer{}, fmt.Errorf("unable to create central-cache layer\n%w", err)
	}
	layer.LayerTypes = libcnb.LayerTypes{Build: true, Cache: true}
	if err := os.MkdirAll(layer.Path, 0o755); err != nil {
		return libcnb.Layer{}, err
	}

	if entries, err := os.ReadDir(filepath.Join(layer.Path, "repositories")); err == nil && len(entries) > 0 {
		b.Logger.Header("Reusing cached Ballerina Central packages")
	}
	return layer, nil
}

// writeSettings copies Settings.toml from a ballerina-settings binding into the Ballerina home.
// The caller removes it after the build, so it is never cached or exported.
func (b Build) writeSettings(bindings libcnb.Bindings, home string) (string, error) {
	var found []libcnb.Binding
	for _, binding := range bindings {
		if strings.EqualFold(binding.Type, SettingsBindingType) {
			found = append(found, binding)
		}
	}
	switch len(found) {
	case 0:
		return "", nil
	case 1:
	default:
		return "", fmt.Errorf("found %d bindings of type %s; provide at most one", len(found), SettingsBindingType)
	}

	src, ok := found[0].SecretFilePath("Settings.toml")
	if !ok {
		return "", fmt.Errorf("binding %s of type %s has no Settings.toml", found[0].Name, SettingsBindingType)
	}
	dst := filepath.Join(home, "Settings.toml")
	if err := sherpa.CopyFileFrom(src, dst); err != nil {
		return "", fmt.Errorf("unable to copy Settings.toml from binding %s\n%w", found[0].Name, err)
	}
	b.Logger.Headerf("Using Settings.toml from binding %s", found[0].Name)
	return dst, nil
}

// executableJAR finds the single executable JAR bal build writes to target/bin.
func executableJAR(dir string) (string, error) {
	jars, err := filepath.Glob(filepath.Join(dir, "target", "bin", "*.jar"))
	if err != nil {
		return "", err
	}
	switch len(jars) {
	case 0:
		return "", fmt.Errorf("bal build produced no executable JAR in target/bin; " +
			"the package needs a main function or a service to be runnable")
	case 1:
		return jars[0], nil
	default:
		return "", fmt.Errorf("bal build produced %d JARs in target/bin (%s); expected one",
			len(jars), strings.Join(jars, ", "))
	}
}

// buildOutput keeps a copy of target/ for later buildpacks, such as a platform extension that
// reads the OpenAPI specs or config schema. It is never part of the image.
func (b Build) buildOutput(context libcnb.BuildContext, target string) (libcnb.Layer, error) {
	layer, err := context.Layers.Layer("build-output")
	if err != nil {
		return libcnb.Layer{}, fmt.Errorf("unable to create build-output layer\n%w", err)
	}
	if layer, err = layer.Reset(); err != nil {
		return libcnb.Layer{}, fmt.Errorf("unable to reset build-output layer\n%w", err)
	}
	if err := sherpa.CopyDir(target, layer.Path); err != nil {
		return libcnb.Layer{}, fmt.Errorf("unable to copy %s\n%w", target, err)
	}
	layer.LayerTypes = libcnb.LayerTypes{Build: true}
	layer.BuildEnvironment.Override(BuildOutputEnv, layer.Path)
	return layer, nil
}

// app puts the JAR in a launch layer and makes it the default process.
func (b Build) app(context libcnb.BuildContext, jar string) (libcnb.Layer, libcnb.Process, error) {
	layer, err := context.Layers.Layer("app")
	if err != nil {
		return libcnb.Layer{}, libcnb.Process{}, fmt.Errorf("unable to create app layer\n%w", err)
	}
	if layer, err = layer.Reset(); err != nil {
		return libcnb.Layer{}, libcnb.Process{}, fmt.Errorf("unable to reset app layer\n%w", err)
	}
	dst := filepath.Join(layer.Path, filepath.Base(jar))
	if err := sherpa.CopyFileFrom(jar, dst); err != nil {
		return libcnb.Layer{}, libcnb.Process{}, fmt.Errorf("unable to copy %s\n%w", jar, err)
	}
	layer.LayerTypes = libcnb.LayerTypes{Launch: true}
	b.Logger.Headerf("Executable JAR %s", filepath.Base(jar))

	return layer, libcnb.Process{
		Type:      "web",
		Command:   []string{"java"},
		Arguments: []string{"-jar", dst},
		Default:   true,
	}, nil
}

func clearDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
