package build

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2/sherpa"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/project"
)

// c2cWorkdir is the working directory of code-to-cloud images. A relative target in Cloud.toml
// is relative to it, as in a Dockerfile COPY.
const c2cWorkdir = "/home/ballerina"

// configFilesEnv lists the Config.toml files a Ballerina program reads.
const configFilesEnv = "BAL_CONFIG_FILES"

// cloudRule says why the buildpack doesn't use the Cloud.toml keys under a prefix.
type cloudRule struct {
	prefix string
	warn   bool
	reason string
}

// cloudRules cover the code-to-cloud schema. [[container.copy.files]] is the only part the
// buildpack uses. The first matching prefix wins.
var cloudRules = []cloudRule{
	{"container.copy.files", false, ""},
	{"container.image.name", false, "the platform names the image, e.g. pack build <name>"},
	{"container.image.repository", false, "the platform names the image, e.g. pack build <name>"},
	{"container.image.tag", false, "the platform names the image, e.g. pack build <name>"},
	{"container.image.base", true, "the run image comes from the builder, or pack build --run-image"},
	{"container.image.entrypoint", true, "the image starts the JAR with the buildpack's web process"},
	{"container.image.user", true, "the run image decides which user the app runs as"},
	{"settings", false, "these settings only affect code-to-cloud's own output"},
	{"cloud", false, "deployment and runtime configuration are the platform's job"},
	{"graalvm", false, "native images are not supported"},
}

// CloudNote is a log line about Cloud.toml keys the buildpack doesn't use.
type CloudNote struct {
	Warning bool
	Message string
}

// CloudNotes groups the keys set in Cloud.toml by why they are ignored, one note per reason, in
// the order the reasons first appear.
func CloudNotes(keys []string) []CloudNote {
	type group struct {
		warn bool
		keys []string
	}
	var reasons []string
	groups := map[string]*group{}
	for _, k := range keys {
		warn, reason := false, "not a code-to-cloud key this buildpack knows"
		for _, r := range cloudRules {
			if k == r.prefix || strings.HasPrefix(k, r.prefix+".") {
				warn, reason = r.warn, r.reason
				break
			}
		}
		if reason == "" {
			continue
		}
		if groups[reason] == nil {
			groups[reason] = &group{warn: warn}
			reasons = append(reasons, reason)
		}
		groups[reason].keys = append(groups[reason].keys, k)
	}

	notes := make([]CloudNote, 0, len(reasons))
	for _, r := range reasons {
		g := groups[r]
		notes = append(notes, CloudNote{Warning: g.warn, Message: fmt.Sprintf("Cloud.toml: ignoring %s: %s", strings.Join(g.keys, ", "), r)})
	}
	return notes
}

// CloudFile is a [[container.copy.files]] entry resolved for the image.
type CloudFile struct {
	// Source is the file or directory in the application, and Target where Cloud.toml asks for it.
	Source, Target string

	// Path is where it goes, relative to the cloud-files layer: the target without its leading
	// slash. Buildpacks can only add files under /layers and /workspace, so the target's absolute
	// path in the image can't be used.
	Path string
}

// IsConfig reports whether the file is a Ballerina Config.toml, which the program finds through
// BAL_CONFIG_FILES.
func (f CloudFile) IsConfig() bool {
	return path.Base(f.Target) == "Config.toml"
}

// ResolveCloudFiles checks the [[container.copy.files]] entries. A source is relative to the
// package, as for bal build, and must stay inside the application.
func ResolveCloudFiles(appDir, pkgDir string, files []project.CopyFile) ([]CloudFile, error) {
	var out []CloudFile
	for _, f := range files {
		if f.SourceFile == "" || f.Target == "" {
			return nil, fmt.Errorf("Cloud.toml: every [[container.copy.files]] entry needs sourceFile and target")
		}
		if filepath.IsAbs(f.SourceFile) {
			return nil, fmt.Errorf("Cloud.toml: sourceFile %q must be relative to the package; the build only has the application's files", f.SourceFile)
		}
		src := filepath.Join(pkgDir, f.SourceFile)
		rel, err := filepath.Rel(appDir, src)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("Cloud.toml: sourceFile %q points outside the application", f.SourceFile)
		}
		info, err := os.Stat(src)
		if err != nil {
			return nil, fmt.Errorf("Cloud.toml: unable to find sourceFile %q\n%w", f.SourceFile, err)
		}
		if err := linksStayInside(appDir, src); err != nil {
			return nil, fmt.Errorf("Cloud.toml: sourceFile %q %w", f.SourceFile, err)
		}

		target := f.Target
		if !path.IsAbs(target) {
			target = path.Join(c2cWorkdir, target)
		}
		if strings.HasSuffix(f.Target, "/") && !info.IsDir() {
			target = path.Join(target, filepath.Base(src))
		}
		target = path.Clean(target)
		if target == "/" {
			return nil, fmt.Errorf("Cloud.toml: target %q is the root directory", f.Target)
		}
		out = append(out, CloudFile{Source: src, Target: target, Path: strings.TrimPrefix(target, "/")})
	}
	return out, nil
}

// linksStayInside fails when src, or a file under it, is a symlink that resolves outside appDir.
// Copying follows symlinks, so such a link would put a file from elsewhere on the build machine,
// such as a binding's secret, in the image.
func linksStayInside(appDir, src string) error {
	root, err := filepath.EvalSymlinks(appDir)
	if err != nil {
		return err
	}
	inside := func(p string) (string, error) {
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("links to %s, outside the application", real)
		}
		return real, nil
	}
	real, err := inside(src)
	if err != nil {
		return err
	}
	// WalkDir doesn't follow a root that is a symlink, so walk the directory it resolves to.
	return filepath.WalkDir(real, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if _, err := inside(p); err != nil {
				return fmt.Errorf("contains %s, which %w", p, err)
			}
		}
		return nil
	})
}

// cloudFiles puts the Cloud.toml copy files in a launch layer. Config.toml files are added to
// BAL_CONFIG_FILES as a default, so a BAL_CONFIG_FILES set at runtime still replaces them, as it
// replaces the Config.toml a code-to-cloud image has in its working directory.
func (b Build) cloudFiles(context libcnb.BuildContext, files []CloudFile) (libcnb.Layer, error) {
	layer, err := context.Layers.Layer("cloud-files")
	if err != nil {
		return libcnb.Layer{}, fmt.Errorf("unable to create cloud-files layer\n%w", err)
	}
	if layer, err = layer.Reset(); err != nil {
		return libcnb.Layer{}, fmt.Errorf("unable to reset cloud-files layer\n%w", err)
	}

	b.Logger.Headerf("Copying %d file(s) from Cloud.toml [[container.copy.files]]", len(files))
	var configs []string
	for _, f := range files {
		dst := filepath.Join(layer.Path, filepath.FromSlash(f.Path))
		info, err := os.Stat(f.Source)
		if err != nil {
			return libcnb.Layer{}, err
		}
		if info.IsDir() {
			err = sherpa.CopyDir(f.Source, dst)
		} else {
			err = sherpa.CopyFileFrom(f.Source, dst)
		}
		if err != nil {
			return libcnb.Layer{}, fmt.Errorf("unable to copy %s\n%w", f.Source, err)
		}

		switch {
		case f.IsConfig():
			configs = append(configs, dst)
			b.Logger.Bodyf("%s: in %s, so it is in the image; anyone who can pull the image can read it", dst, configFilesEnv)
		default:
			b.Logger.Bodyf("%s: Cloud.toml asks for %s, which a buildpack can't write; read it from this path instead", dst, f.Target)
		}
	}
	if len(configs) > 0 {
		layer.LaunchEnvironment.Default(configFilesEnv, strings.Join(configs, string(os.PathListSeparator)))
	}
	layer.LayerTypes = libcnb.LayerTypes{Launch: true}
	return layer, nil
}
