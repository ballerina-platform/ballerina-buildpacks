package build

import (
	"fmt"
	"strings"

	"github.com/mattn/go-shellwords"
)

// ownedFlags are bal build flags that would change what the buildpack produces, so users
// cannot pass them through BP_BALLERINA_BUILD_ARGS.
var ownedFlags = map[string]string{
	"--cloud":   "the buildpack produces the image; code-to-cloud output is not used",
	"--output":  "the buildpack decides where the executable is written",
	"-o":        "the buildpack decides where the executable is written",
	"--graalvm": "native images are not supported yet",
}

// Options are the build settings that become bal build arguments.
type Options struct {
	Sticky    bool
	Offline   bool
	ExtraArgs string
}

// Args returns the arguments for bal, starting with "build". Extra arguments are split like a
// shell would split them, but never run through a shell.
func Args(o Options) ([]string, error) {
	args := []string{"build"}
	if o.Sticky {
		args = append(args, "--sticky")
	}
	if o.Offline {
		args = append(args, "--offline")
	}

	// Variables, backticks and $(...) stay literal; nothing is ever expanded or run.
	parser := shellwords.NewParser()
	extra, err := parser.Parse(o.ExtraArgs)
	if err != nil {
		return nil, fmt.Errorf("unable to parse BP_BALLERINA_BUILD_ARGS %q\n%w", o.ExtraArgs, err)
	}
	// The parser stops at ;, &&, | and the like. Fail rather than silently drop the rest.
	if parser.Position >= 0 {
		return nil, fmt.Errorf("BP_BALLERINA_BUILD_ARGS %q contains a shell operator at position %d; "+
			"pass only arguments for bal build", o.ExtraArgs, parser.Position)
	}
	for _, a := range extra {
		name, _, _ := strings.Cut(a, "=")
		if reason, owned := ownedFlags[name]; owned {
			return nil, fmt.Errorf("BP_BALLERINA_BUILD_ARGS cannot contain %s: %s", name, reason)
		}
	}
	return append(args, extra...), nil
}

// TestArgs returns the arguments for bal test, which runs before bal build when
// BP_BALLERINA_RUN_TESTS is true. It shares the flags that decide how dependencies resolve with
// bal build. BP_BALLERINA_BUILD_ARGS holds bal build arguments, so it doesn't apply.
func TestArgs(o Options) []string {
	args := []string{"test"}
	if o.Sticky {
		args = append(args, "--sticky")
	}
	if o.Offline {
		args = append(args, "--offline")
	}
	return args
}
