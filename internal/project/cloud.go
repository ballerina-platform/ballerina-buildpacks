package project

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// CloudToml is the code-to-cloud configuration file of a Ballerina package.
const CloudToml = "Cloud.toml"

// Cloud is the part of Cloud.toml a buildpack can act on.
type Cloud struct {
	// CopyFiles are the [[container.copy.files]] entries.
	CopyFiles []CopyFile

	// Keys are the dotted keys set in the file, such as container.image.tag, sorted. Entries of
	// arrays of tables appear once, by their table name, such as container.copy.files.sourceFile.
	Keys []string
}

// CopyFile is a [[container.copy.files]] entry: a file or directory of the package to put in the
// image at an absolute path.
type CopyFile struct {
	SourceFile string `toml:"sourceFile"`
	Target     string `toml:"target"`
}

// LoadCloud parses Cloud.toml in dir. It returns nil when the package has none.
func LoadCloud(dir string) (*Cloud, error) {
	var c struct {
		Container struct {
			Copy struct {
				Files []CopyFile `toml:"files"`
			} `toml:"copy"`
		} `toml:"container"`
	}
	md, err := toml.DecodeFile(filepath.Join(dir, CloudToml), &c)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("unable to parse %s\n%w", CloudToml, err)
	}

	seen := map[string]bool{}
	var keys []string
	for _, k := range md.Keys() {
		// Only leaf keys: tables and arrays of tables show up through their keys.
		if t := md.Type(k...); t == "Hash" || t == "ArrayHash" {
			continue
		}
		key := k.String()
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)

	cloud := &Cloud{CopyFiles: c.Container.Copy.Files, Keys: keys}
	for i, f := range cloud.CopyFiles {
		cloud.CopyFiles[i] = CopyFile{SourceFile: strings.TrimSpace(f.SourceFile), Target: strings.TrimSpace(f.Target)}
	}
	return cloud, nil
}
