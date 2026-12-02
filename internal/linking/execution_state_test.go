package linking

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

type executionObservation struct {
	Directory, Value, Hidden, Path, SDK, Search, Locale string
}

// TestLinkExecutionProcess observes the real subprocess's environment and cwd;
// only invocations with the test-only marker write an output artifact.
// Rules: rules/compiler/linking.md — §60.
func TestLinkExecutionProcess(t *testing.T) {
	if !slices.Contains(os.Args, "--observe-link-execution") {
		return
	}
	directory, err := os.Getwd()
	if err != nil {
		os.Exit(8)
	}
	observation := executionObservation{Directory: directory, Value: os.Getenv("SEC_LINK_VALUE"), Hidden: os.Getenv("SEC_LINK_HIDDEN"), Path: os.Getenv("PATH"), SDK: os.Getenv("SDKROOT"), Search: os.Getenv("LIBRARY_PATH"), Locale: os.Getenv("LC_ALL")}
	data, err := json.Marshal(observation)
	if err != nil || os.WriteFile(os.Args[len(os.Args)-1], data, 0600) != nil {
		os.Exit(9)
	}
	os.Exit(0)
}

// executionTestRequest selects an absolute helper tool and relative output.
// Rules: rules/compiler/linking.md — §§53,60.
func executionTestRequest(t *testing.T) DriverRequest {
	t.Helper()
	tool, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return DriverRequest{Tool: tool, Target: "fixture-target", Output: "observation.json", Arguments: []string{"-test.run=^TestLinkExecutionProcess$", "--", "--observe-link-execution"}, WorkingDirectory: t.TempDir()}
}

// observeExecution reads independently emitted process evidence.
// Rules: rules/compiler/linking.md — §60.
func observeExecution(t *testing.T, path string) executionObservation {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var observation executionObservation
	if err := json.Unmarshal(data, &observation); err != nil {
		t.Fatal(err)
	}
	return observation
}

// TestPreparedLinkExecution freezes cwd/environment/argv before callers mutate
// inputs or host state. SDK, search and locale facts are exact explicit inputs.
// Rules: rules/compiler/linking.md — §§58-60,65.
func TestPreparedLinkExecution(t *testing.T) {
	request := executionTestRequest(t)
	request.Environment = []string{"SEC_LINK_VALUE=frozen", "SDKROOT=selected-sdk", "LIBRARY_PATH=selected-search", "LC_ALL=C", "PATH=selected-tool-path"}
	invocation, err := PrepareDriverInvocation(request)
	if err != nil {
		t.Fatal(err)
	}
	baseline := invocation.Facts()
	if baseline.Tool != request.Tool || baseline.Output != filepath.Join(request.WorkingDirectory, request.Output) || baseline.WorkingDirectory != request.WorkingDirectory || baseline.Target != request.Target || !reflect.DeepEqual(baseline.Arguments, request.Arguments) || !slices.IsSorted(baseline.Environment) {
		t.Fatal("incomplete process facts")
	}
	request.Environment[0] = "SEC_LINK_VALUE=mutated"
	request.Arguments[0] = "mutated"
	copyFacts := invocation.Facts()
	copyFacts.Arguments[0], copyFacts.Environment[0] = "mutated", "mutated"
	if !reflect.DeepEqual(invocation.Facts(), baseline) {
		t.Fatal("facts alias caller-owned slices")
	}
	t.Setenv("SEC_LINK_VALUE", "parent-change")
	t.Setenv("SEC_LINK_HIDDEN", "must-not-leak")
	t.Setenv("SDKROOT", "wrong-sdk")
	t.Setenv("PATH", "unusable-parent-path")
	t.Chdir(t.TempDir())
	if err := RunPreparedDriver(context.Background(), invocation); err != nil {
		t.Fatal(err)
	}
	observation := observeExecution(t, baseline.Output)
	want := executionObservation{Directory: baseline.WorkingDirectory, Value: "frozen", Path: "selected-tool-path", SDK: "selected-sdk", Search: "selected-search", Locale: "C"}
	if !reflect.DeepEqual(observation, want) {
		t.Fatal("prepared execution inherited later host state", observation)
	}
	// An explicitly empty environment stays empty (apart from the Windows
	// process transport's snapshotted SYSTEMROOT requirement).
	request = executionTestRequest(t)
	request.Environment = []string{}
	if err := RunDriver(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	empty := observeExecution(t, filepath.Join(request.WorkingDirectory, request.Output))
	if empty != (executionObservation{Directory: request.WorkingDirectory}) {
		t.Fatal("empty environment inherited parent variables", empty)
	}
}

// TestInheritedLinkExecutionSnapshot resolves a PATH-selected tool once and
// models legacy caller state before changes to cwd/PATH/environment.
// Rules: rules/compiler/linking.md — §§53,60.
func TestInheritedLinkExecutionSnapshot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH fixture uses Unix symlinks")
	}
	request := executionTestRequest(t)
	directory := request.WorkingDirectory
	tool := filepath.Join(directory, "selected-driver")
	if err := os.Symlink(request.Tool, tool); err != nil {
		t.Fatal(err)
	}
	t.Chdir(directory)
	t.Setenv("PATH", directory)
	t.Setenv("SEC_LINK_VALUE", "inherited-snapshot")
	request.Tool, request.WorkingDirectory = "selected-driver", ""
	invocation, err := PrepareDriverInvocation(request)
	if err != nil || invocation.Facts().Tool != tool {
		t.Fatal("tool was not resolved before execution", err)
	}
	t.Setenv("PATH", "now-missing")
	t.Setenv("SEC_LINK_VALUE", "later-parent")
	t.Chdir(t.TempDir())
	if err := RunPreparedDriver(context.Background(), invocation); err != nil {
		t.Fatal(err)
	}
	observation := observeExecution(t, filepath.Join(directory, request.Output))
	if observation.Directory != directory || observation.Path != directory || observation.Value != "inherited-snapshot" {
		t.Fatal("legacy state was re-read at execution", observation)
	}
}

// TestLinkExecutionValidation rejects ambiguous/unresolved execution metadata
// using the existing invocation diagnostic, without disclosing variable values.
// Rules: rules/compiler/linking.md — §§53,60,63-64.1.
func TestLinkExecutionValidation(t *testing.T) {
	for _, change := range []func(*DriverRequest){
		func(r *DriverRequest) { r.Tool = "ambient-tool" },
		func(r *DriverRequest) { r.WorkingDirectory = "relative" },
		func(r *DriverRequest) { r.WorkingDirectory += "\x00" },
		func(r *DriverRequest) { r.Output = "" },
		func(r *DriverRequest) { r.Output += "\x00" },
		func(r *DriverRequest) { r.Tool += "\x00" },
		func(r *DriverRequest) { r.Environment = []string{"missing-separator"} },
		func(r *DriverRequest) { r.Environment = []string{"=invalid"} },
		func(r *DriverRequest) { r.Environment = []string{"KEY=secret\x00value"} },
		func(r *DriverRequest) { r.Environment = []string{"KEY=secret-value", "KEY=other"} },
	} {
		request := executionTestRequest(t)
		change(&request)
		invocation, err := PrepareDriverInvocation(request)
		var failure *Failure
		if !errors.As(err, &failure) || failure.Class != ToolchainInvocationFailure || failure.DiagnosticID() != "S1262" || invocation.issued || strings.Contains(err.Error(), "secret-value") {
			t.Fatal("invalid execution state accepted or disclosed", err)
		}
	}
	if err := RunPreparedDriver(context.Background(), DriverInvocation{}); err == nil {
		t.Fatal("unissued invocation executed")
	}
}

// TestLinkExecutionDirectoryFailure preserves the previous artifact and removes
// staged files when a frozen working directory cannot be entered at launch.
// Rules: rules/compiler/linking.md — §§50-51,60,64.1.
func TestLinkExecutionDirectoryFailure(t *testing.T) {
	request := executionTestRequest(t)
	directory := request.WorkingDirectory
	request.Output = filepath.Join(directory, "existing-output")
	request.WorkingDirectory = filepath.Join(directory, "missing-cwd")
	if err := os.WriteFile(request.Output, []byte("previous artifact"), 0600); err != nil {
		t.Fatal(err)
	}
	var failure *Failure
	if err := RunDriver(context.Background(), request); !errors.As(err, &failure) || failure.Class != ToolchainInvocationFailure {
		t.Fatal("bad execution cwd misclassified", err)
	}
	data, err := os.ReadFile(request.Output)
	if err != nil || string(data) != "previous artifact" {
		t.Fatal("directory failure changed old output", err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 1 || entries[0].Name() != "existing-output" {
		t.Fatal("directory failure leaked staging files", err)
	}
}

// TestFrozenLinkExecutionClang compiles relative source/header paths under an
// explicit CPATH/cwd and links/runs through direct and GNU response transport.
// Ambient PATH/CPATH changes cannot redirect the prepared compilation.
// Rules: rules/compiler/linking.md — §§53-54,58-60.
func TestFrozenLinkExecutionClang(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture explicitly selects Linux Clang execution")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed")
	}
	directory := t.TempDir()
	if err := os.Mkdir(filepath.Join(directory, "include"), 0700); err != nil {
		t.Fatal(err)
	}
	for path, code := range map[string]string{
		filepath.Join(directory, "fixture.c"):             "#include <selected.h>\nint main(void) { return SELECTED == 7 ? 0 : 1; }\n",
		filepath.Join(directory, "include", "selected.h"): "#define SELECTED 7\n",
	} {
		if err := os.WriteFile(path, []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	environment := []string{"PATH=" + os.Getenv("PATH"), "CPATH=include", "LC_ALL=C"}
	var invocations []DriverInvocation
	for _, transport := range []ResponseFileStyle{"", GNUResponseFile} {
		invocation, err := PrepareDriverInvocation(DriverRequest{Tool: clang, Target: "fixture-Linux", Output: "program", Arguments: []string{"fixture.c"}, ResponseFile: transport, WorkingDirectory: directory, Environment: environment})
		if err != nil {
			t.Fatal(err)
		}
		invocations = append(invocations, invocation)
	}
	t.Chdir(t.TempDir())
	t.Setenv("CPATH", "wrong-headers")
	t.Setenv("PATH", "wrong-tools")
	for _, invocation := range invocations {
		if err := RunPreparedDriver(context.Background(), invocation); err != nil {
			t.Fatal(err)
		}
		if err := exec.Command(filepath.Join(directory, "program")).Run(); err != nil {
			t.Fatal("frozen compile/link/run failed", err)
		}
	}
}
