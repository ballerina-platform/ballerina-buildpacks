package jre

import (
	"fmt"
	"os"
	"strings"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/cacerts"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/java"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/sbom"
)

// Build installs the JRE that the plan asks for.
type Build struct {
	Logger log.Logger
}

func (b Build) Build(context libcnb.BuildContext, _ *libcnb.BuildResult) ([]libpak.Contributable, error) {
	pr := libpak.PlanEntryResolver{Plan: context.Plan}
	entry, ok, err := pr.Resolve(PlanEntry)
	if err != nil {
		return nil, fmt.Errorf("unable to resolve %s plan entry\n%w", PlanEntry, err)
	}
	if !ok {
		return nil, nil
	}
	b.Logger.Title(context.Buildpack.Info.Name, context.Buildpack.Info.Version, context.Buildpack.Info.Homepage)

	md, err := libpak.NewBuildModuleMetadata(context.Buildpack.Metadata)
	if err != nil {
		return nil, fmt.Errorf("unable to read buildpack metadata\n%w", err)
	}
	cr, err := libpak.NewConfigurationResolver(md)
	if err != nil {
		return nil, fmt.Errorf("unable to create configuration resolver\n%w", err)
	}
	cr.LogConfiguration(b.Logger)

	requested, _ := entry.Metadata["version"].(string)
	override, _ := cr.Resolve("BP_JVM_VERSION")
	javaVersion, warning, err := SelectJava(requested, override)
	if err != nil {
		return nil, err
	}
	if warning != "" {
		b.Logger.Headerf("WARNING: %s", warning)
	}

	dr, err := libpak.NewDependencyResolver(md, context.StackID) //nolint:staticcheck // stack ID is empty on API 0.10, which matches every entry
	if err != nil {
		return nil, fmt.Errorf("unable to create dependency resolver\n%w", err)
	}
	jvmType, _ := cr.Resolve("BP_JVM_TYPE")
	id, err := DependencyID(jvmType)
	if err != nil {
		return nil, err
	}
	dep, err := dr.Resolve(id, constraint(javaVersion))
	if err != nil {
		return nil, fmt.Errorf("this buildpack has no %s for Java %s on this architecture\n%w", strings.ToUpper(id), javaVersion, err)
	}

	dc, err := libpak.NewDependencyCache(context.Buildpack.Info.ID, context.Buildpack.Info.Version, context.Buildpack.Path, context.Platform.Bindings, b.Logger)
	if err != nil {
		return nil, fmt.Errorf("unable to create dependency cache\n%w", err)
	}

	certs, err := buildCertificates(context.Platform.Bindings, os.Getenv)
	if err != nil {
		return nil, err
	}

	types := libcnb.LayerTypes{
		Build:  isTrue(entry.Metadata["build"]),
		Cache:  isTrue(entry.Metadata["build"]),
		Launch: isTrue(entry.Metadata["launch"]),
	}
	tool := sbom.Tool{Name: context.Buildpack.Info.ID, Version: context.Buildpack.Info.Version}
	contributables := []libpak.Contributable{NewJRE(dep, dc, types, certs, tool, b.Logger)}
	if types.Launch {
		// Loads ca-certificates bindings into the truststore when the container starts.
		contributables = append(contributables, NewHelper(context.Buildpack.Path, b.Logger))
	}
	return contributables, nil
}

// buildCertificates collects the CA certificates to import at build time: ca-certificates
// bindings, SSL_CERT_FILE and SSL_CERT_DIR.
func buildCertificates(bindings libcnb.Bindings, getenv func(string) string) ([]cacerts.Certificate, error) {
	fromBindings, err := cacerts.FromBindings(bindings)
	if err != nil {
		return nil, err
	}
	fromEnv, err := cacerts.FromEnvironment(getenv)
	if err != nil {
		return nil, err
	}
	return append(fromBindings, fromEnv...), nil
}

// SelectJava decides which Java release to install from the release the plan requests (the one
// the Ballerina distribution needs) and BP_JVM_VERSION. An override below the requested release
// fails, because bal and the compiled application need at least that release. A higher one is
// allowed with a warning.
func SelectJava(requested, override string) (version, warning string, err error) {
	requested, override = strings.TrimSpace(requested), strings.TrimSpace(override)
	if override == "" {
		if requested == "" {
			return "", "", fmt.Errorf("no Java version was requested; set BP_JVM_VERSION")
		}
		return requested, "", nil
	}
	if requested == "" {
		return override, "", nil
	}

	want, err := java.Major(override)
	if err != nil {
		return "", "", fmt.Errorf("BP_JVM_VERSION=%s is not a Java release such as 21\n%w", override, err)
	}
	need, err := java.Major(requested)
	if err != nil {
		return "", "", fmt.Errorf("the plan requests Java %q, which is not a Java release\n%w", requested, err)
	}
	switch {
	case want < need:
		return "", "", fmt.Errorf("BP_JVM_VERSION=%s is lower than Java %d, which this Ballerina distribution needs. "+
			"Set BP_JVM_VERSION to %d or higher, or leave it unset", override, need, need)
	case want > need:
		return override, fmt.Sprintf("BP_JVM_VERSION=%s overrides Java %d, which this Ballerina distribution was released with", override, need), nil
	}
	return override, "", nil
}

// DependencyID returns the manifest dependency id for BP_JVM_TYPE: "jre" for JRE (the default)
// and "jdk" for JDK, in any case.
func DependencyID(jvmType string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(jvmType)) {
	case "", "JRE":
		return "jre", nil
	case "JDK":
		return "jdk", nil
	}
	return "", fmt.Errorf("BP_JVM_TYPE=%s is not supported; use JRE or JDK", jvmType)
}

// constraint turns a bare feature release such as "21" into "21.*"; anything else is passed through.
func constraint(v string) string {
	if !strings.ContainsAny(v, ".*<>=~^ ") {
		return v + ".*"
	}
	return v
}

func isTrue(v interface{}) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(t, "true")
	}
	return false
}
