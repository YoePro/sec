package linking

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// DriverExecutionFacts records concrete process inputs, including SDK/sysroot,
// search-path and locale settings supplied through argv/environment. This is
// transport evidence, not a LinkEnvironment or target qualification. Freezing
// paths does not freeze tool/SDK/filesystem contents or provide a sandbox.
// Rules: rules/compiler/linking.md — §§4,52-54,58-60,62,65.
type DriverExecutionFacts struct {
	Tool             string
	Target           string
	Output           string
	Arguments        []string
	ResponseFile     ResponseFileStyle
	WorkingDirectory string
	Environment      []string
	Reproducibility  LinkReproducibilityFacts
	LinkEnvironment  string
}

// DriverInvocation is an issued immutable process plan. Callers can inspect a
// detached Facts snapshot and replay it without recapturing ambient state.
// Rules: rules/compiler/linking.md — §§58-60,65.
type DriverInvocation struct {
	issued  bool
	request DriverRequest
	facts   DriverExecutionFacts
}

// Facts returns detached process inputs, preserving invocation immutability.
// Rules: rules/compiler/linking.md — §§60,65.
func (invocation DriverInvocation) Facts() DriverExecutionFacts {
	facts := invocation.facts
	facts.Arguments = append([]string(nil), facts.Arguments...)
	facts.Environment = append([]string{}, facts.Environment...)
	return facts
}

// PrepareDriverInvocation snapshots cwd, resolved executable, absolute output,
// argv, response style and the complete selected environment. Legacy callers
// explicitly model their inherited state here; selected environments can supply
// a complete environment and cwd instead. An explicit cwd/environment requires
// an absolute tool, so another process PATH never selects its executable.
// Relative outputs resolve against the frozen execution cwd. Explicit
// reproducibility contracts bind environment/target/tool and freeze the selected
// facility arguments and build mode. This does not
// authorize host SDK/default libraries as target semantics or prove tool identity.
// Rules: rules/compiler/linking.md — §§4,52-54,58-61,64.1,65.
func PrepareDriverInvocation(request DriverRequest) (DriverInvocation, error) {
	fail := func(detail string, cause error) (DriverInvocation, error) {
		return DriverInvocation{}, &Failure{Class: ToolchainInvocationFailure, Tool: request.Tool, Target: request.Target, Output: request.Output, Detail: detail, Cause: cause}
	}
	directory := request.WorkingDirectory
	if directory == "" {
		var err error
		directory, err = os.Getwd()
		if err != nil {
			return fail("cannot snapshot linker working directory", err)
		}
	}
	if !filepath.IsAbs(directory) || strings.IndexByte(directory, 0) >= 0 {
		return fail("linker working directory must be an absolute path", nil)
	}
	directory = filepath.Clean(directory)
	if request.Output == "" || strings.IndexByte(request.Output, 0) >= 0 {
		return fail("linker output path must be nonempty and contain no NUL", nil)
	}
	output := request.Output
	if !filepath.IsAbs(output) {
		output = filepath.Join(directory, output)
	}
	tool := request.Tool
	if !filepath.IsAbs(tool) {
		if request.Environment != nil || request.WorkingDirectory != "" {
			return fail("an explicit linker execution environment requires an absolute tool path", nil)
		}
		var err error
		tool, err = exec.LookPath(tool)
		if err != nil {
			return fail("linker driver not found", err)
		}
		if !filepath.IsAbs(tool) {
			tool = filepath.Join(directory, tool)
		}
	}
	if strings.IndexByte(tool, 0) >= 0 {
		return fail("linker tool path contains NUL", nil)
	}
	variables := request.Environment
	if variables == nil {
		variables = os.Environ()
	}
	environment, err := canonicalDriverEnvironment(variables)
	if err != nil {
		return fail("invalid linker execution environment", err)
	}
	facts := DriverExecutionFacts{Tool: filepath.Clean(tool), Target: request.Target, Output: filepath.Clean(output), Arguments: append([]string(nil), request.Arguments...), ResponseFile: request.ResponseFile, WorkingDirectory: directory, Environment: environment, LinkEnvironment: request.LinkEnvironment}
	if request.Reproducibility != nil {
		facts.Arguments, facts.Reproducibility, err = request.Reproducibility.prepare(facts.LinkEnvironment, facts.Tool, facts.Target, facts.Arguments)
		if err != nil {
			return fail("cannot prepare reproducible linker output", err)
		}
	}
	// Retain only diagnostic and output-sink fields from the caller. Mutable
	// request slices are not consulted when executing this issued invocation.
	request.Arguments, request.Environment = nil, nil
	request.Reproducibility = nil
	return DriverInvocation{issued: true, request: request, facts: facts}, nil
}

// canonicalDriverEnvironment snapshots exact values, rejects ambiguous duplicate
// keys and sorts entries independently of map/producer order. Windows drive-cwd
// entries and case-insensitive keys follow host process transport, not target
// semantics. Diagnostics never include environment values.
// Rules: rules/compiler/linking.md — §§59-60,63.
func canonicalDriverEnvironment(variables []string) ([]string, error) {
	seen := map[string]bool{}
	environment := make([]string, 0, len(variables))
	for _, variable := range variables {
		index := strings.IndexByte(variable, '=')
		if index == 0 && runtime.GOOS == "windows" {
			index = 1 + strings.IndexByte(variable[1:], '=')
		}
		if index <= 0 || strings.IndexByte(variable, 0) >= 0 {
			return nil, fmt.Errorf("malformed environment entry")
		}
		key := variable[:index]
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
		}
		if seen[key] {
			return nil, fmt.Errorf("duplicate environment key %q", key)
		}
		seen[key] = true
		environment = append(environment, variable)
	}
	// Go's Windows process transport supplies SYSTEMROOT implicitly when it
	// is absent. Snapshot that required fact now so replay never rereads it.
	if runtime.GOOS == "windows" && !seen["SYSTEMROOT"] {
		environment = append(environment, "SYSTEMROOT="+os.Getenv("SYSTEMROOT"))
	}
	sort.Strings(environment)
	return environment, nil
}
