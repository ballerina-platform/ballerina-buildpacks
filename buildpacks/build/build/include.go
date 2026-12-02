package build

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
)

// Included is the result of matching BP_BALLERINA_INCLUDE_FILES against a package directory.
type Included struct {
	// Files are the matched regular files, as slash-separated paths relative to the package.
	Files []string
	// Skipped are matched files that are never kept, such as Config.toml.
	Skipped []string
	// Unmatched are the patterns that matched nothing.
	Unmatched []string
}

// IncludeFiles finds the files under dir that the colon-separated globs in patterns select.
// A pattern is relative to dir and uses path.Match syntax per segment, plus ** for any number of
// directories. A pattern that matches a directory selects everything under it, so "resources"
// and "resources/**" are the same.
func IncludeFiles(dir string, patterns string) (Included, error) {
	var result Included
	globs, err := parsePatterns(patterns)
	if err != nil || len(globs) == 0 {
		return result, err
	}

	used := make([]bool, len(globs))
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		matched := false
		for i, g := range globs {
			if selects(g, strings.Split(rel, "/")) {
				used[i], matched = true, true
			}
		}
		switch {
		case !matched:
		case path.Base(rel) == "Config.toml":
			result.Skipped = append(result.Skipped, rel)
		default:
			result.Files = append(result.Files, rel)
		}
		return nil
	})
	if err != nil {
		return Included{}, fmt.Errorf("unable to list files in %s\n%w", dir, err)
	}

	for i, g := range globs {
		if !used[i] {
			result.Unmatched = append(result.Unmatched, strings.Join(g, "/"))
		}
	}
	return result, nil
}

func parsePatterns(patterns string) ([][]string, error) {
	var globs [][]string
	for _, raw := range strings.Split(patterns, ":") {
		p := strings.Trim(strings.TrimSpace(raw), "/")
		if p == "" {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(raw), "/") {
			return nil, fmt.Errorf("BP_BALLERINA_INCLUDE_FILES: %q must be relative to the package directory", raw)
		}
		segs := strings.Split(p, "/")
		for _, s := range segs {
			if s == ".." {
				return nil, fmt.Errorf("BP_BALLERINA_INCLUDE_FILES: %q must stay inside the package directory", raw)
			}
			if _, err := path.Match(s, ""); err != nil {
				return nil, fmt.Errorf("BP_BALLERINA_INCLUDE_FILES: %q is not a valid pattern\n%w", raw, err)
			}
		}
		globs = append(globs, segs)
	}
	return globs, nil
}

// selects reports whether the glob matches the file or one of the directories above it.
func selects(glob []string, file []string) bool {
	for i := 1; i <= len(file); i++ {
		if match(glob, file[:i]) {
			return true
		}
	}
	return false
}

func match(glob []string, segs []string) bool {
	if len(glob) == 0 {
		return len(segs) == 0
	}
	if glob[0] == "**" {
		for i := 0; i <= len(segs); i++ {
			if match(glob[1:], segs[i:]) {
				return true
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	ok, _ := path.Match(glob[0], segs[0])
	return ok && match(glob[1:], segs[1:])
}
