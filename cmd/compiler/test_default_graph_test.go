package main

import (
	"os"
	"strings"
	"testing"
)

// Target defaults follow production imports, including aliases and transitive
// edges; test-only imports and unrelated/integration modules add no test roots.
// Rules: rules/tooling/cli.md — §§12.3.2–12.3.3,12.4,12.5;
// rules/tooling/testing.md — §§25,26,28.
func TestNamedTestDefaultGraph(t *testing.T) {
	root := projectSelectorFixture(t, "../../testdata/projects/test_default_graph")
	t.Chdir(root)
	for _, test := range []struct {
		name            string
		args            []string
		selected, plans int
	}{
		{"all declared variants", []string{"product", "--list"}, 12, 3},
		{"one variant", []string{"product", "--variant", "first", "--list"}, 4, 1},
		{"physical filter", []string{"product", "--target", "linux-amd64", "--list"}, 8, 2},
		{"name intersection", []string{"product", "--list", "--run", "^leaf$"}, 3, 3},
		{"empty name intersection", []string{"product", "--list", "--run", "^absent$"}, 0, 3},
		{"explicit integration replaces default", []string{"product", "--variant", "first", "--module", "tests/integration", "--list"}, 1, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			report := namedScopeReport(t, 0, test.args...)
			if report.Summary.Selected != test.selected || len(report.Plans) != test.plans || report.Summary.CompilationFailed != 0 {
				t.Fatal(report)
			}
			seen := map[string]bool{}
			for _, module := range report.Modules {
				if module.ModuleIdentity == nil || module.Plan == nil {
					t.Fatal("missing canonical identity or plan", module)
				}
				path := module.ModuleIdentity.CanonicalImportPath
				key := module.Plan.Variant + ":" + path
				if seen[key] {
					t.Fatal("duplicate module execution", key)
				}
				seen[key] = true
				if path == "support" || path == "unrelated" || path == "tests/integration" && test.plans != 1 {
					t.Fatal("unselected test root", key)
				}
				if module.Plan.Variant == "foreign" && path == "x86" || module.Plan.Variant != "foreign" && path == "arm" {
					t.Fatal("another Variant's import entered the default test graph", key)
				}
			}
		})
	}
}

// Default scope uses the same native harness and unavailable-execution result
// as explicit scope; tests never silently substitute the host for a Variant.
// Rules: rules/tooling/cli.md — §12.5(4); rules/tooling/testing.md — §§26.3,30.4,34.
func TestNamedTestDefaultGraphExecution(t *testing.T) {
	root := projectSelectorFixture(t, "../../testdata/projects/test_default_graph")
	t.Chdir(root)
	if hostCompilerTarget().String() != "linux-arm64" {
		report := namedScopeReport(t, testExitExecutionUnavailable, "product", "--variant", "foreign", "--run", "^app$")
		if report.Summary.Selected != 1 || report.Summary.ExecutionUnavailable != 1 || report.Summary.Passed != 0 || report.Summary.Skipped != 0 {
			t.Fatal(report)
		}
	}
	if os.Getenv("SEC_MLIR_BIN") == "" || hostCompilerTarget().String() != "linux-amd64" {
		t.Skip("requires configured native linux-amd64 toolchain")
	}
	report := namedScopeReport(t, 0, "product", "--variant", "first")
	if report.Summary.Selected != 4 || report.Summary.Passed != 4 || report.Summary.Failed != 0 || report.Summary.Skipped != 0 || report.Summary.ExecutionUnavailable != 0 || report.Summary.ExecutionFailed != 0 {
		t.Fatal(report)
	}
}

// A declared Target wins over a same-spelled legacy directory. Its selected
// production graph remains mandatory even when no test name matches.
// Rules: rules/tooling/cli.md — §§12.2.1,12.3.2–12.3.3,12.6.
func TestNamedTestDefaultGraphInvalidProduction(t *testing.T) {
	root := projectSelectorFixture(t, "../../testdata/projects/test_named_scope")
	t.Chdir(root)
	for _, args := range [][]string{{"broken", "--list"}, {"broken", "--list", "--run", "^absent$"}} {
		report := namedScopeReport(t, testExitCompilationFailure, args...)
		if report.Summary.CompilationFailed != 1 || report.Summary.Selected != 0 || !strings.Contains(report.Modules[0].Module, "production graph") {
			t.Fatal(report)
		}
	}
}
