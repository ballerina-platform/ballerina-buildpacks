// Package project reads the parts of a Ballerina package that the buildpacks act on.
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	BallerinaToml    = "Ballerina.toml"
	DependenciesToml = "Dependencies.toml"
)

// Project is a Ballerina package on disk.
type Project struct {
	// Path is the absolute path of the package directory.
	Path string

	// Distribution is [package].distribution from Ballerina.toml, if set.
	Distribution string

	// DependenciesDistribution is [ballerina].distribution-version from Dependencies.toml, if set.
	DependenciesDistribution string

	// Org, Name and Version identify the package.
	Org, Name, Version string

	// Cloud is [build-options].cloud from Ballerina.toml, if set.
	Cloud string
}

// Dir returns the package directory for an application, honouring a relative project path.
// The project path must stay inside the application directory.
func Dir(appPath, projectPath string) (string, error) {
	if projectPath == "" {
		return appPath, nil
	}
	if filepath.IsAbs(projectPath) {
		return "", fmt.Errorf("project path %q must be relative to the application root", projectPath)
	}
	dir := filepath.Join(appPath, projectPath)
	rel, err := filepath.Rel(appPath, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("project path %q points outside the application root", projectPath)
	}
	return dir, nil
}

// Exists reports whether dir contains a Ballerina.toml.
func Exists(dir string) (bool, error) {
	_, err := os.Stat(filepath.Join(dir, BallerinaToml))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("unable to stat %s\n%w", BallerinaToml, err)
}

// Load parses Ballerina.toml and, when present, Dependencies.toml in dir.
func Load(dir string) (Project, error) {
	var b struct {
		Package struct {
			Org          string `toml:"org"`
			Name         string `toml:"name"`
			Version      string `toml:"version"`
			Distribution string `toml:"distribution"`
		} `toml:"package"`
		BuildOptions struct {
			Cloud string `toml:"cloud"`
		} `toml:"build-options"`
	}
	if _, err := toml.DecodeFile(filepath.Join(dir, BallerinaToml), &b); err != nil {
		return Project{}, fmt.Errorf("unable to parse %s\n%w", BallerinaToml, err)
	}

	p := Project{
		Path:         dir,
		Distribution: strings.TrimSpace(b.Package.Distribution),
		Org:          b.Package.Org,
		Name:         b.Package.Name,
		Version:      b.Package.Version,
		Cloud:        strings.TrimSpace(b.BuildOptions.Cloud),
	}

	var d struct {
		Ballerina struct {
			DistributionVersion string `toml:"distribution-version"`
		} `toml:"ballerina"`
	}
	if _, err := toml.DecodeFile(filepath.Join(dir, DependenciesToml), &d); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Project{}, fmt.Errorf("unable to parse %s\n%w", DependenciesToml, err)
	}
	p.DependenciesDistribution = strings.TrimSpace(d.Ballerina.DistributionVersion)

	return p, nil
}
