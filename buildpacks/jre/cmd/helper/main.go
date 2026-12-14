// Command helper holds the jre buildpack's exec.d programs, which run when the container starts.
package main

import (
	"github.com/buildpacks/libcnb/v2"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/jre/jre"
)

func main() {
	libcnb.RunExecD(map[string]libcnb.ExecD{
		jre.CertificatesExecD: jre.NewRuntimeCertificates(),
	})
}
