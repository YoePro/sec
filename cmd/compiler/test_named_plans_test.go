package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// namedScopeReport runs the actual test command with its declared plan context.
// Rules: rules/tooling/cli.md §12.5; rules/tooling/testing.md §§26,31.
func namedScopeReport(t *testing.T, status int, args ...string) testRunReport {
	t.Helper()
	var output bytes.Buffer
	code := runTestCommand(append([]string{"--json"}, args...), &output)
	if code != status {
		t.Fatalf("%v: status %d, want %d; %s", args, code, status, output.String())
	}
	var report testRunReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatalf("%v: %s", err, output.String())
	}
	return report
}

// Rules: rules/tooling/cli.md §§12.3.3,12.4,12.5.
func TestNamedTestPlansSelection(t *testing.T) {
	root := projectSelectorFixture(t, "../../testdata/projects/test_named_scope")
	t.Chdir(root)
	beforeTarget, beforeVariant, beforeProfile := cliPlanTarget, cliCBindingVariant, cliBuildProfile
	report := namedScopeReport(t, 0, "app", "--module", "calc", "--list", "--run", "^context$")
	if report.Summary.Selected != 3 || len(report.Plans) != 3 || len(report.Modules) != 3 {
		t.Fatal(report)
	}
	for index, variant := range []string{"first", "second", "foreign"} {
		plan := report.Plans[index]
		if plan.Target != "app" || plan.Variant != variant || plan.Profile != "checked" || report.Modules[index].Plan == nil || *report.Modules[index].Plan != plan {
			t.Fatal("lost named context", report)
		}
	}
	one := namedScopeReport(t, 0, "app", "--module", "calc", "--variant", "second", "--list", "--run", "^context$")
	if one.Summary.Selected != 1 || len(one.Plans) != 1 || one.Plans[0].Variant != "second" {
		t.Fatal(one)
	}
	physical := namedScopeReport(t, 0, "app", "--module", "calc", "--target", "linux-amd64", "--list", "--run", "^context$")
	if physical.Summary.Selected != 2 || len(physical.Plans) != 2 {
		t.Fatal("physical filter invented/dropped a declared Variant", physical)
	}
	broken := namedScopeReport(t, testExitCompilationFailure, "broken", "--module", "tests/integration", "--variant", "first", "--list")
	if broken.Summary.CompilationFailed != 1 || broken.Summary.Selected != 0 {
		t.Fatal("explicit integration scope hid invalid Target production", broken)
	}
	if cliPlanTarget != beforeTarget || cliCBindingVariant != beforeVariant || cliBuildProfile != beforeProfile {
		t.Fatal("test command leaked plan context")
	}
}

// Rules: rules/tooling/cli.md §§12.2.1,12.5; projects.md §§22,25.
func TestNamedTestPlansRejectInvalidContext(t *testing.T) {
	root := projectSelectorFixture(t, "../../testdata/projects/test_named_scope")
	t.Chdir(root)
	for _, args := range [][]string{
		{"missing", "--module", "calc"},
		{"app", "--module", "calc", "--variant", "missing"},
		{"app", "--module", "calc", "--variant", "first", "--target", "linux-arm64"},
		{"--module", "calc", "--variant", "first"},
		{"--module", "calc", "--profile", "other"},
		{"app", "--module", "calc", "--profile", "unavailable", "--run", "no-match"},
		{"app", "--module", "calc", "--variant", "first", "--variant", "second"},
		{"app", "--variant", "first"},
	} {
		var output bytes.Buffer
		if status := runTestCommand(append([]string{"--list"}, args...), &output); status != 1 {
			t.Fatalf("accepted %v: %d %s", args, status, output.String())
		}
	}
}

// Rules: rules/tooling/cli.md §12.5(4); rules/tooling/testing.md §§30.4,34-35.
func TestNamedTestPlansForeignUnavailable(t *testing.T) {
	if hostCompilerTarget().String() == "linux-arm64" {
		t.Skip("fixture's foreign Variant is native on this host")
	}
	root := projectSelectorFixture(t, "../../testdata/projects/test_named_scope")
	t.Chdir(root)
	report := namedScopeReport(t, testExitExecutionUnavailable, "app", "--module", "calc", "--variant", "foreign", "--run", "^context$")
	if report.Summary.Selected != 1 || report.Summary.ExecutionUnavailable != 1 || report.Summary.Passed != 0 || report.Summary.Skipped != 0 || report.Plans[0].Platform != "linux-arm64" {
		t.Fatal(report)
	}
	if !strings.Contains(report.Modules[0].Tests[0].Message, "linux-arm64") {
		t.Fatal("foreign configuration replaced by another failure", report)
	}
}

// Rules: rules/tooling/cli.md §§12.3.3,12.4,12.5; testing.md §§26,28-31.
func TestNamedTestPlansNative(t *testing.T) {
	if os.Getenv("SEC_MLIR_BIN") == "" || hostCompilerTarget().String() != "linux-amd64" {
		t.Skip("requires configured native linux-amd64 toolchain")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("requires clang")
	}
	root := projectSelectorFixture(t, "../../testdata/projects/test_named_scope")
	t.Chdir(root)
	manifest := filepath.Join(root, ".sec", "sec.toml")
	before, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		args                                  []string
		selected, passed, unavailable, status int
	}{
		{[]string{"app", "--module", "calc", "--run", "^context$"}, 3, 2, 1, testExitExecutionUnavailable},
		{[]string{"app", "--module", "tests/integration", "--variant", "first"}, 1, 1, 0, 0},
		{[]string{"app", "--file", "calc/context_test.sec", "--variant", "first", "--profile", "other", "--run", "^override$"}, 1, 1, 0, 0},
	} {
		report := namedScopeReport(t, test.status, test.args...)
		if report.Summary.Selected != test.selected || report.Summary.Passed != test.passed || report.Summary.ExecutionUnavailable != test.unavailable || report.Summary.Skipped != 0 || report.Summary.Failed != 0 || report.Summary.ExecutionFailed != 0 {
			t.Fatal(report)
		}
	}
	after, err := os.ReadFile(manifest)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("test command changed build metadata", err)
	}
}
