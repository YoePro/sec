package main

import (
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// Another module's public immutable module-level values are read as
// cfg.LIMIT and a module-internal one is rejected; the imported module is built only for the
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
}

// Generic functions, constrained calls, methods, properties, statics and unions
// of another module specialize for the importing module's types, and owned
// values passed through them are destroyed once.
// Rules: rules/compiler/monomorphization.md — §§ 6, 9–10; rules/projects/modules.md — §§ 8–9.
func TestImportedTemplatesRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/imported_templates/main.sec"); err != nil {
		t.Fatalf("imported_templates: status = %v, want 0 (another status names the failing case)", err)
	}
}

// An interface may inherit a generic requirement of another module; both
// modules' conforming types then satisfy that module's own constraints.
// Rules: rules/declarations/interfaces.md — §§ 5, 9; rules/projects/modules.md — §§ 8–9.
func TestInterfaceInheritanceAcrossModulesRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/interface_modules/main.sec"); err != nil {
		t.Fatalf("interface_modules: status = %v, want 0", err)
	}
}

// A view made in one module answers ToString() in another: both modules build
// the same table shape, and the text names the type's own module.
// Rules: rules/compiler/compiler_known_members.md — §§ 15(3), 61A(3);
// rules/declarations/interfaces.md — § 7.2(3)-(5), (8).
func TestInterfaceTextsAcrossModulesRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/interface_texts/main.sec"); err != nil {
		t.Fatalf("interface_texts: status = %v, want 0 (another status names the failing case)", err)
	}
}

// An array length may be a constant expression over module constants, also of
// another module, and a binding larger than any object of the target is an
// error in its source.
// Rules: rules/foundations/grammar.md — § 104; rules/collections/collections.md — §§ 5.1-5.2.
func TestConstantArrayLengths(t *testing.T) {
	stdout, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/array_extent_invalid.sec")
	if code == 0 || !strings.Contains(stdout+stderr, "Big is larger than any object of the target may be") {
		t.Fatalf("array extent: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/module_constant_length/main.sec"); err != nil {
		t.Fatalf("module_constant_length: status = %v, want 0", err)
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

// A mutable static of another module, or of one instance of its generic type,
// is one location in the linked program. The program also keeps apart modules
// of the same name and overloads at one position in two files.
// Rules: rules/declarations/static.md — §§ 6, 14; rules/compiler/linking.md — § 24;
// rules/compiler/monomorphization.md — § 11; rules/projects/modules.md — §§ 6-9.
func TestSharedStaticsAcrossModulesRunNatively(t *testing.T) {
	if err := runNativeProgram(t, "../../testdata/build/native/shared_statics/main.sec"); err != nil {
		t.Fatalf("shared_statics: status = %v, want 0 (another status names the failing case)", err)
	}
}

// A returned reference to static storage names the declaring module's one
// location, whichever module calls, and never a static of the same name here.
// Rules: rules/declarations/static.md — §§ 3, 5A, 14; rules/memory/lifetime_analysis.md — § 28.
func TestStaticReferencesAcrossModulesRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/static_references/main.sec"); err != nil {
		t.Fatalf("static_references: status = %v, want 0 (another status names the failing case)", err)
	}
}

// Members named through a generic owner, `Counter[T].Count`, resolve in the
// module that declares the type, and each instance keeps its own storage.
// Rules: rules/declarations/static.md — § 14; rules/declarations/generics.md — §§ 9, 17;
// rules/projects/modules.md — §§ 7-9.
func TestImportedGenericMembersRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/imported_generic_members/main.sec"); err != nil {
		t.Fatalf("imported_generic_members: status = %v, want 0 (another status names the failing case)", err)
	}
}

// The conversion function and an ordinary function of an imported unit run in
// the module that declares the unit; `<U>(v)` and `<U>.U(v)` are one function.
// Rules: rules/types/units.md — § 31; rules/projects/modules.md — §§ 7-9.
func TestImportedUnitFunctionsRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/imported_unit_functions/main.sec"); err != nil {
		t.Fatalf("imported_unit_functions: status = %v, want 0 (another status names the failing case)", err)
	}
}

// Views of imported interfaces reach imported and local types, also through a
// second module that views the same conformance.
// Rules: rules/declarations/interfaces.md — § 7.2(2), (5), (7);
// rules/projects/modules.md — §§ 7-9.
func TestImportedInterfacesRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if err := runNativeProgram(t, "../../testdata/build/native/imported_interfaces/main.sec"); err != nil {
		t.Fatalf("imported_interfaces: status = %v, want 0 (another status names the failing case)", err)
	}
}
