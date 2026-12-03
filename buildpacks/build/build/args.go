package build

import (
	"fmt"
	"strings"

	"github.com/mattn/go-shellwords"
)

// ExtraBuildArgsEnv is where buildpacks ordered before this one add bal build arguments, by
// appending to it in their layer's build environment with a space as the delimiter. It is kept
// apart from BP_BALLERINA_BUILD_ARGS, which belongs to the user.
const ExtraBuildArgsEnv = "BALLERINA_EXTRA_BUILD_ARGS"

// ownedFlags are bal build flags that would change what the buildpack produces, so neither users
// nor other buildpacks can pass them.
var ownedFlags = map[string]string{
	"--cloud":   "the buildpack produces the image; code-to-cloud output is not used",
	"--output":  "the buildpack decides where the executable is written",
	"-o":        "the buildpack decides where the executable is written",
	"--graalvm": "native images are not supported yet",
}

// Options are the build settings that become bal build arguments.
type Options struct {
	Sticky  bool
	Offline bool

	// ExtensionArgs come from ExtraBuildArgsEnv, and ExtraArgs from BP_BALLERINA_BUILD_ARGS.
	ExtensionArgs string
	ExtraArgs     string
}

// Args returns the arguments for bal, starting with "build". Arguments from other buildpacks come
// before the user's, so the user's win where bal takes the last value of an option. Both are split
// like a shell would split them, but never run through a shell.
func Args(o Options) ([]string, error) {
	args := []string{"build"}
	if o.Sticky {
		args = append(args, "--sticky")
	}
	if o.Offline {
		args = append(args, "--offline")
	}
	for _, in := range []struct{ name, value string }{
		{ExtraBuildArgsEnv, o.ExtensionArgs},
		{"BP_BALLERINA_BUILD_ARGS", o.ExtraArgs},
	} {
		extra, err := parse(in.name, in.value)
		if err != nil {
			return nil, err
		}
		args = append(args, extra...)
	}
	return args, nil
}

func parse(name, value string) ([]string, error) {
	// Variables, backticks and $(...) stay literal; nothing is ever expanded or run.
	parser := shellwords.NewParser()
	extra, err := parser.Parse(value)
	if err != nil {
		return nil, fmt.Errorf("unable to parse %s %q\n%w", name, value, err)
	}
	// The parser stops at ;, &&, | and the like. Fail rather than silently drop the rest.
	if parser.Position >= 0 {
		return nil, fmt.Errorf("%s %q contains a shell operator at position %d; "+
			"pass only arguments for bal build", name, value, parser.Position)
	}
	for _, a := range extra {
		flag, _, _ := strings.Cut(a, "=")
		if reason, owned := ownedFlags[flag]; owned {
			return nil, fmt.Errorf("%s cannot contain %s: %s", name, flag, reason)
		}
	}
	return extra, nil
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
