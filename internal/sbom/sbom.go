// Package sbom writes CycloneDX SBOMs (<layer>.sbom.cdx.json, Buildpack API 0.10) for the layers
// the buildpacks contribute. libpak writes Syft JSON for dependency layers; CycloneDX from a
// manifest entry is written here.
package sbom

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	cdx "github.com/CycloneDX/cyclonedx-go"
	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2"
)

// MediaType is the sbom-formats entry a buildpack.toml must declare for the lifecycle to accept
// the files this package writes.
const MediaType = "application/vnd.cyclonedx+json"

// Tool identifies the buildpack that wrote an SBOM.
type Tool struct {
	Name, Version string
}

// NewBOM returns an empty BOM that names the tool. It has no serial number or timestamp, so the
// same input always gives the same file.
func NewBOM(tool Tool) *cdx.BOM {
	bom := cdx.NewBOM()
	if tool.Name != "" {
		bom.Metadata = &cdx.Metadata{Tools: &cdx.ToolsChoice{Components: &[]cdx.Component{{
			Type:    cdx.ComponentTypeApplication,
			Name:    tool.Name,
			Version: tool.Version,
		}}}}
	}
	return bom
}

// Dependency describes a manifest dependency as a CycloneDX component: name, version, PURL, CPE,
// licenses, SHA-256 and download location.
func Dependency(dep libpak.BuildModuleDependency) cdx.Component {
	c := cdx.Component{
		Type:    cdx.ComponentTypeApplication,
		Name:    dep.Name,
		Version: dep.Version,
	}
	if purls := dep.GetPURLS(); len(purls) > 0 && purls[0] != "" {
		c.PackageURL = purls[0]
		c.BOMRef = purls[0]
	}
	if len(dep.CPEs) > 0 {
		c.CPE = dep.CPEs[0]
	}
	if sum := dep.GetChecksum(); sum.Hash() != "" && strings.EqualFold(sum.Algorithm(), "sha256") {
		c.Hashes = &[]cdx.Hash{{Algorithm: cdx.HashAlgoSHA256, Value: sum.Hash()}}
	}
	if len(dep.Licenses) > 0 {
		licenses := cdx.Licenses{}
		for _, l := range dep.Licenses {
			licenses = append(licenses, license(l))
		}
		c.Licenses = &licenses
	}
	if dep.URI != "" {
		c.ExternalReferences = &[]cdx.ExternalReference{{Type: cdx.ERTypeDistribution, URL: dep.URI}}
	}
	return c
}

// license uses an SPDX expression for compound licenses (GPL-2.0 WITH Classpath-exception-2.0)
// and an SPDX identifier otherwise.
func license(l libpak.BuildModuleDependencyLicense) cdx.LicenseChoice {
	if strings.Contains(l.Type, " ") {
		return cdx.LicenseChoice{Expression: l.Type}
	}
	return cdx.LicenseChoice{License: &cdx.License{ID: l.Type, URL: l.URI}}
}

// ForDependency returns a BOM with the dependency as its only component.
func ForDependency(dep libpak.BuildModuleDependency, tool Tool) *cdx.BOM {
	bom := NewBOM(tool)
	bom.Components = &[]cdx.Component{Dependency(dep)}
	return bom
}

// BallerinaPackage describes a Ballerina package. There is no registered PURL type for Ballerina,
// so the PURL is generic with the org as its namespace: pkg:generic/ballerina/http@2.14.1. A
// version with build metadata has its + percent-encoded, as the PURL spec requires.
func BallerinaPackage(org, name, version string) cdx.Component {
	purl := fmt.Sprintf("pkg:generic/%s/%s@%s", org, name, strings.ReplaceAll(version, "+", "%2B"))
	return cdx.Component{
		BOMRef:     purl,
		Type:       cdx.ComponentTypeLibrary,
		Group:      org,
		Name:       name,
		Version:    version,
		PackageURL: purl,
	}
}

// ForApplication returns a BOM whose subject is the application and whose components are the
// packages it contains.
func ForApplication(app cdx.Component, components []cdx.Component, tool Tool) *cdx.BOM {
	bom := NewBOM(tool)
	if bom.Metadata == nil {
		bom.Metadata = &cdx.Metadata{}
	}
	bom.Metadata.Component = &app
	bom.Components = &components
	return bom
}

// Write writes the BOM as CycloneDX 1.5 JSON.
func Write(path string, bom *cdx.BOM) error {
	buf := &bytes.Buffer{}
	if err := cdx.NewBOMEncoder(buf, cdx.BOMFileFormatJSON).SetPretty(true).EncodeVersion(bom, cdx.SpecVersion1_5); err != nil {
		return fmt.Errorf("unable to encode the CycloneDX SBOM\n%w", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("unable to write %s\n%w", path, err)
	}
	return nil
}

// WriteLayer writes the BOM next to the layer, where the lifecycle picks it up.
func WriteLayer(layer libcnb.Layer, bom *cdx.BOM) error {
	return Write(layer.SBOMPath(libcnb.CycloneDXJSON), bom)
}
