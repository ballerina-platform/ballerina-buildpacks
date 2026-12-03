package jre

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"
	"github.com/paketo-buildpacks/libpak/v2/sherpa"
	"golang.org/x/sys/unix"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/cacerts"
)

// CertificatesExecD is the name of the exec.d program that loads CA certificates at launch. The
// helper binary dispatches on it.
const CertificatesExecD = "ca-certificates"

// Helper contributes a launch layer with the buildpack's helper binary, linked into exec.d so the
// launcher runs it before the application starts.
type Helper struct {
	BuildpackPath string
	Logger        log.Logger
}

func NewHelper(buildpackPath string, logger log.Logger) Helper {
	return Helper{BuildpackPath: buildpackPath, Logger: logger}
}

func (h Helper) Name() string {
	return "helper"
}

func (h Helper) Contribute(layer *libcnb.Layer) error {
	l, err := layer.Reset()
	if err != nil {
		return fmt.Errorf("unable to reset helper layer\n%w", err)
	}
	*layer = l

	bin := filepath.Join(layer.Path, "bin", "helper")
	if err := sherpa.CopyFileFrom(filepath.Join(h.BuildpackPath, "bin", "helper"), bin); err != nil {
		return fmt.Errorf("unable to copy the helper\n%w", err)
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(layer.Exec.Path, 0o755); err != nil {
		return err
	}
	if err := os.Symlink(filepath.Join("..", "bin", "helper"), layer.Exec.FilePath(CertificatesExecD)); err != nil {
		return fmt.Errorf("unable to link the helper into exec.d\n%w", err)
	}
	h.Logger.Bodyf("Added %s to load %s bindings at launch", CertificatesExecD, cacerts.BindingType)
	layer.LayerTypes = libcnb.LayerTypes{Launch: true}
	return nil
}

// RuntimeCertificates is the exec.d program that adds the certificates in ca-certificates
// bindings, present when the container starts, to the JVM's truststore. When the truststore in
// the image can't be written (the usual case: it belongs to the build user), it works on a copy
// and points the JVM at the copy through JAVA_TOOL_OPTIONS.
type RuntimeCertificates struct {
	Getenv  func(string) string
	TempDir string
	Out     io.Writer
}

func NewRuntimeCertificates() RuntimeCertificates {
	return RuntimeCertificates{Getenv: os.Getenv, TempDir: os.TempDir(), Out: os.Stdout}
}

func (r RuntimeCertificates) Execute() (map[string]string, error) {
	root := r.Getenv(libcnb.EnvServiceBindings)
	if root == "" {
		root = r.Getenv("CNB_BINDINGS")
	}
	if root == "" {
		return nil, nil
	}
	bindings, err := libcnb.NewBindingsFromPath(root)
	if err != nil {
		return nil, fmt.Errorf("unable to read bindings in %s\n%w", root, err)
	}
	certs, err := cacerts.FromBindings(bindings)
	if err != nil || len(certs) == 0 {
		return nil, err
	}

	javaHome := r.Getenv("JAVA_HOME")
	if javaHome == "" {
		return nil, fmt.Errorf("JAVA_HOME is not set, so there is no truststore to add %s bindings to", cacerts.BindingType)
	}
	truststore := TruststorePath(javaHome)
	var env map[string]string
	if unix.Access(truststore, unix.W_OK) != nil {
		copied := filepath.Join(r.TempDir, "ballerina-truststore")
		if err := sherpa.CopyFileFrom(truststore, copied); err != nil {
			return nil, fmt.Errorf("unable to copy the truststore %s to %s, which %s bindings need\n%w", truststore, copied, cacerts.BindingType, err)
		}
		if err := os.Chmod(copied, 0o600); err != nil {
			return nil, err
		}
		truststore = copied
		opts := strings.TrimSpace(r.Getenv("JAVA_TOOL_OPTIONS") + " -Djavax.net.ssl.trustStore=" + copied)
		env = map[string]string{"JAVA_TOOL_OPTIONS": opts}
	}

	if err := cacerts.Import(truststore, certs); err != nil {
		return nil, err
	}
	_, _ = fmt.Fprintf(r.Out, "Added %d CA certificate(s) from %s bindings to the JVM truststore\n", len(certs), cacerts.BindingType)
	return env, nil
}
