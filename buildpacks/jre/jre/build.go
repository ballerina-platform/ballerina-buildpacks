package jre

import (
	"fmt"
	"strings"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"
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
	javaVersion := requested
	if v, explicit := cr.Resolve("BP_JVM_VERSION"); explicit && strings.TrimSpace(v) != "" {
		javaVersion = strings.TrimSpace(v)
		if requested != "" && major(javaVersion) != major(requested) {
			b.Logger.Headerf("WARNING: BP_JVM_VERSION=%s overrides Java %s, which this Ballerina distribution was released with", javaVersion, requested)
		}
	}
	if javaVersion == "" {
		return nil, fmt.Errorf("no Java version was requested; set BP_JVM_VERSION")
	}

	dr, err := libpak.NewDependencyResolver(md, context.StackID) //nolint:staticcheck // stack ID is empty on API 0.10, which matches every entry
	if err != nil {
		return nil, fmt.Errorf("unable to create dependency resolver\n%w", err)
	}
	dep, err := dr.Resolve("jre", constraint(javaVersion))
	if err != nil {
		return nil, fmt.Errorf("this buildpack has no JRE for Java %s on this architecture\n%w", javaVersion, err)
	}

	dc, err := libpak.NewDependencyCache(context.Buildpack.Info.ID, context.Buildpack.Info.Version, context.Buildpack.Path, context.Platform.Bindings, b.Logger)
	if err != nil {
		return nil, fmt.Errorf("unable to create dependency cache\n%w", err)
	}

	types := libcnb.LayerTypes{
		Build:  isTrue(entry.Metadata["build"]),
		Cache:  isTrue(entry.Metadata["build"]),
		Launch: isTrue(entry.Metadata["launch"]),
	}
	return []libpak.Contributable{NewJRE(dep, dc, types, b.Logger)}, nil
}

// constraint turns a bare feature release such as "21" into "21.*"; anything else is passed through.
func constraint(v string) string {
	if !strings.ContainsAny(v, ".*<>=~^ ") {
		return v + ".*"
	}
	return v
}

func major(v string) string {
	m, _, _ := strings.Cut(v, ".")
	return m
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
