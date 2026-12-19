package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// Another module's public immutable module-level values are read as
// cfg.LIMIT, a module-internal one is rejected and a mutable one fails closed; the imported module is built only for the
// functions the entry reaches (Scale and its sibling _twice), so its unused
// public Unused, whose dynamic-array growth package 14 cannot lower, never
// blocks the build.
// Rules: rules/declarations/static.md — § 166; rules/foundations/names_scopes_visibility.md — §§ 3, 12;
// rules/compiler/linking.md — §§ 13, 35.
func TestModuleValuesAndDemandedImportsRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/module_values/main.sec"); err != nil {
		t.Fatalf("module_values: status = %v, want 0 (another status names the failing case)", err)
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/module_variable_hidden/main.sec")
	if code == 0 || !strings.Contains(stdout+stderr, "cfg._hidden is not visible outside module cfg") || strings.Contains(stdout+stderr, "Visible") {
		t.Fatalf("hidden module variable: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	// A mutable value has one location in its defining module; a copy in the
	// importer would not see its updates, so the read fails closed.
	program := filepath.Join(t.TempDir(), "program")
	stdout, stderr, code = runCLIForDiagnostics(t, "build", "../../testdata/sema/module_variable_hidden/mutable.sec", "-o", program)
	if code == 0 || !strings.Contains(stdout+stderr, "mutable static cfg.Counter of another module") {
		t.Fatalf("mutable module variable copied: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

// TestCheckDirectoryLoadsImportedModulesOnce checks a directory input whose
// subdirectories are imported modules, including a module imported only by
// another module: each file enters the program once, as its qualified module.
// Rules: rules/projects/modules.md — §§ 8–9, 13.
func TestCheckDirectoryLoadsImportedModulesOnce(t *testing.T) {
	for _, dir := range []string{"../../testdata/build/native/module_values", "../../testdata/build/native/print_numbers"} {
		stdout, stderr, code := runCLIForDiagnostics(t, "check", dir)
		if code != 0 || strings.Contains(stdout+stderr, "S1002") || strings.Contains(stdout+stderr, "S1004") {
			t.Fatalf("check %s: code=%d stdout=%q stderr=%q", dir, code, stdout, stderr)
		}
	}
}
