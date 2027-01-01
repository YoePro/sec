package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// selectorProject activates a real project fixture without putting a nested
// manifest into the repository's own source tree.
// Rules: rules/tooling/cli.md §12; rules/projects/projects.md §4.
func selectorProject(t *testing.T) string {
	return projectSelectorFixture(t, "../../testdata/projects/test_selectors")
}

// projectSelectorFixture activates the supplied fixture's inert manifest.
// Rules: rules/projects/projects.md §4; rules/tooling/cli.md §12.
func projectSelectorFixture(t *testing.T, fixture string) string {
	t.Helper()
	root := t.TempDir()
	if err := filepath.WalkDir(fixture, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(fixture, path)
		if err != nil {
			return err
		}
		if relative == "manifest.toml" {
			relative = filepath.Join(".sec", "sec.toml")
		}
		file := filepath.Join(root, relative)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return err
		}
		return os.WriteFile(file, data, 0600)
	}); err != nil {
		t.Fatal(err)
	}
	return root
}

// projectTestReport uses the actual command, compilation and result path.
// Rules: rules/tooling/testing.md §§26,28-31; rules/tooling/cli.md §12.4.
func projectTestReport(t *testing.T, want int, args ...string) testRunReport {
	t.Helper()
	var output bytes.Buffer
	status := runTestCommand(append([]string{"--json", "--target", "linux-amd64"}, args...), &output)
	if status != want {
		t.Fatalf("status %d, want %d: %s", status, want, output.String())
	}
	var result testRunReport
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatalf("%v: %s", err, output.String())
	}
	return result
}

// Rules: rules/tooling/cli.md §§12.2-12.4; rules/tooling/testing.md §§28.3-28.7.
func TestProjectTestSelectorsCLI(t *testing.T) {
	root := selectorProject(t)
	t.Chdir(filepath.Join(root, "calc"))
	// The selected file's Helper lives in another test file, whose own test
	// must not run. Relative selectors are anchored at the project, not cwd.
	file := projectTestReport(t, 0, "--list", "--file", "calc/cases_test.sec", "--run", "^chosen$")
	if file.Summary.Selected != 1 || file.FilteredOut != 1 || len(file.Modules) != 1 || file.Modules[0].Tests[0].Name != "chosen" ||
		file.Modules[0].ModuleIdentity == nil || file.Modules[0].ModuleIdentity.CanonicalImportPath != "calc" {
		t.Fatal(file)
	}
	implicit := projectTestReport(t, 0, "calc", "--list")
	if implicit.Summary.Selected != 3 || len(implicit.Plans) != 1 || implicit.Plans[0].Target != "calc" || len(implicit.Modules) != 1 {
		t.Fatal("named Target fell back to the same-spelled legacy directory", implicit)
	}
	module := projectTestReport(t, 0, "--list", "--module", "calc", "--module", "calc", "--file", "calc/cases_test.sec")
	if module.Summary.Selected != 3 || len(module.Modules) != 1 {
		t.Fatal(module)
	}
	recursive := projectTestReport(t, 0, "--list", "--module", "calc/...")
	if recursive.Summary.Selected != 4 || len(recursive.Modules) != 2 {
		t.Fatal(recursive)
	}
	integration := projectTestReport(t, 0, "--list", "--module", "tests/calc")
	if integration.Summary.Selected != 1 || len(integration.Modules) != 1 || integration.Modules[0].ModuleIdentity.CanonicalImportPath != "tests/calc" {
		t.Fatal(integration)
	}
	// Same short declarations remain different compiler-owned scope identities.
	combined := projectTestReport(t, 0, "--list", "--module", "calc", "--module", "tests/calc")
	if combined.Summary.Selected != 4 || len(combined.Modules) != 2 || combined.Modules[0].ModuleIdentity.CanonicalImportPath == combined.Modules[1].ModuleIdentity.CanonicalImportPath {
		t.Fatal(combined)
	}
	empty := projectTestReport(t, 0, "--list", "--module", "empty")
	if empty.Summary.Selected != 0 || len(empty.Modules) != 0 {
		t.Fatal(empty)
	}
}

// Rules: rules/tooling/cli.md §§12.2-12.6.
func TestProjectTestSelectorsRejectInvalidScope(t *testing.T) {
	root := selectorProject(t)
	t.Chdir(root)
	for _, args := range [][]string{
		{"--module"}, {"--file"}, {"--module", ""}, {"--file", "--json"},
		{"--module", "Calc"}, {"--module", "calc*"}, {"--module", "calc/../tests/calc"},
		{"--file", "../outside_test.sec"}, {"--file", "calc/calc.sec"},
		{"--file", "calc/windows_test.sec"}, {"--file", "calc/missing_test.sec"},
		{"--module", "calc", root},
	} {
		var output bytes.Buffer
		if status := runTestCommand(append([]string{"--list", "--target", "linux-amd64"}, args...), &output); status == 0 {
			t.Fatalf("accepted %q: %s", args, output.String())
		}
	}
	out := filepath.Join(t.TempDir(), "outside_test.sec")
	if err := os.WriteFile(out, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(root, "escape_test.sec")); err == nil {
		var output bytes.Buffer
		if runTestCommand([]string{"--list", "--file", "escape_test.sec"}, &output) == 0 {
			t.Fatal("symlink escaped project")
		}
	}
}

// Rules: rules/tooling/cli.md §12.5; rules/tooling/testing.md §§30.4,34-35.
func TestProjectTestSelectorsKeepPhysicalTarget(t *testing.T) {
	root := selectorProject(t)
	t.Chdir(root)
	foreign := "linux-arm64"
	if hostCompilerTarget().String() == foreign {
		foreign = "linux-amd64"
	}
	var output bytes.Buffer
	status := runTestCommand([]string{"--json", "--module", "calc", "--target", foreign}, &output)
	var report testRunReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatalf("%v: %s", err, output.String())
	}
	if status != testExitExecutionUnavailable || report.Summary.Selected != 3 || report.Summary.ExecutionUnavailable != 3 ||
		report.Summary.Passed != 0 || report.Summary.Skipped != 0 {
		t.Fatal(status, report)
	}
	for _, module := range report.Modules {
		for _, result := range module.Tests {
			if !strings.Contains(result.Message, foreign) {
				t.Fatal("requested platform was replaced by another failure/plan", result)
			}
		}
	}
}

// Rules: rules/tooling/cli.md §12.7; rules/tooling/testing.md §§26,28.7,32-35.
func TestProjectTestSelectorsNative(t *testing.T) {
	if os.Getenv("SEC_MLIR_BIN") == "" {
		t.Skip("requires the configured native toolchain")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("requires clang")
	}
	if hostCompilerTarget().String() != "linux-amd64" {
		t.Skip("fixture executes on linux-amd64")
	}
	root := selectorProject(t)
	t.Chdir(root)
	for _, test := range []struct {
		args     []string
		filtered int
	}{
		{[]string{"--file", "calc/cases_test.sec", "--run", "^chosen$"}, 1},
		{[]string{"--file", "calc/cases_test.sec", "--module", "calc", "--run", "^chosen$"}, 2},
		{[]string{"--module", "tests/calc"}, 0},
	} {
		result := projectTestReport(t, 0, test.args...)
		if result.Summary.Selected != 1 || result.Summary.Passed != 1 || result.Summary.Skipped != 0 || result.Summary.ExecutionUnavailable != 0 ||
			result.Summary.ExecutionFailed != 0 || result.FilteredOut != test.filtered {
			t.Fatal(result)
		}
	}
}

// Rules: rules/tooling/cli.md §12; rules/tooling/testing.md §28.3.
func TestProjectTestSelectorsHelp(t *testing.T) {
	command, found := findCLICommand("test")
	if !found {
		t.Fatal("missing test help")
	}
	text := strings.Join(command.Synopsis, "\n") + command.Details
	for _, required := range []string{"--module", "--file", "project root", "--run", "production-graph project white-box tests"} {
		if !strings.Contains(text, required) {
			t.Fatalf("help missing %q", required)
		}
	}
}
