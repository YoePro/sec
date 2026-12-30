package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/linking"
	"sec/internal/testsupport"
)

// buildWithLinkPlan builds a source and reads the plan it kept.
func buildWithLinkPlan(t *testing.T, input string) (linking.LinkPlanReport, string) {
	t.Helper()
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil || hostCompilerTarget().String() != "linux-amd64" {
		t.Skip("needs clang on linux-amd64")
	}
	program := filepath.Join(t.TempDir(), "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", input, "-o", program, "--keep-link-plan"); code != 0 {
		t.Fatal(code, stderr)
	}
	return readLinkPlan(t, program+".link.json"), program
}

func readLinkPlan(t *testing.T, path string) linking.LinkPlanReport {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report linking.LinkPlanReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func requiredDescriptions(report linking.LinkPlanReport) string {
	var lines []string
	for _, required := range report.Required {
		lines = append(lines, required.Description)
	}
	return strings.Join(lines, "\n")
}

func libraryImports(report linking.LinkPlanReport) string {
	var symbols []string
	for _, library := range report.Libraries {
		symbols = append(symbols, library.Symbols...)
	}
	return " " + strings.Join(symbols, " ") + " "
}

// The physical entry leads to the generated one, to main and, at normal
// shutdown, to the destruction of static storage.
// Rules: rules/compiler/linking.md — §§ 17, 34–39, 65; rules/declarations/static.md — § 20.
func TestLinkPlanKeepsEntryAndShutdown(t *testing.T) {
	report, _ := buildWithLinkPlan(t, "../../testdata/build/native/static_shutdown.sec")
	roots := map[string]string{}
	for _, root := range report.Roots {
		roots[root.ID] = root.Kind
	}
	for id, kind := range map[string]string{"entry:physical": "executable-entry", "entry:generated": "executable-entry", "entry:source": "executable-entry", "shutdown:static-destruction": "shutdown"} {
		if roots[id] != kind {
			t.Errorf("root %s = %q, want %q", id, roots[id], kind)
		}
	}
	required := requiredDescriptions(report)
	for _, want := range []string{"main::main()", "$static-teardown", "static "} {
		if !strings.Contains(required, want) {
			t.Errorf("the image does not have to keep %s:\n%s", want, required)
		}
	}
}

// A foreign declaration is no import until reachable code uses it, and a C
// callback bridge is kept by the code that hands it out, never as a root.
// Rules: rules/compiler/linking.md — §§ 14, 40–42.
func TestLinkPlanForeignImportsAndCallbacks(t *testing.T) {
	directory := t.TempDir()
	input := filepath.Join(directory, "main.sec")
	if err := os.WriteFile(input, []byte("module main\n\nunsafe extern \"C\" fn abs(value: c::int) c::int\nunsafe extern \"C\" fn labs(value: c::long) c::long\n\nfn main() int {\n    unsafe {\n        return int(abs(-9))\n    }\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, _ := buildWithLinkPlan(t, input)
	if imports := libraryImports(report); !strings.Contains(imports, " abs ") || strings.Contains(imports, " labs ") {
		t.Fatal(imports)
	}
	report, _ = buildWithLinkPlan(t, "../../testdata/build/native/foreign_callbacks.sec")
	for _, root := range report.Roots {
		if root.Kind == "callback" {
			t.Fatal("a callback bridge is a root", root)
		}
	}
	if imports := libraryImports(report); !strings.Contains(imports, " qsort ") {
		t.Fatal(imports)
	}
}

// Modules are joined through canonical identities, and a mutable static they
// share is one definition.
// Rules: rules/compiler/linking.md — §§ 9, 15, 18–19, 24.
func TestLinkPlanJoinsModules(t *testing.T) {
	report, _ := buildWithLinkPlan(t, "../../testdata/build/native/imported_statics/main.sec")
	var objects []string
	for _, input := range report.Inputs {
		if input.Kind == "SecObject" {
			objects = append(objects, input.Name)
		}
	}
	if strings.Join(objects, " ") != "module:main module:pool" {
		t.Fatal(objects)
	}
	shared := 0
	for _, required := range report.Required {
		if strings.HasPrefix(required.Symbol, "sec_shared_") {
			shared++
		}
	}
	if shared == 0 {
		t.Fatal(report.Required)
	}
}

// An unknown C function is reported with its declaration and its user, before
// the linker runs, and the previous program stays.
// Rules: rules/compiler/linking.md — §§ 21, 41, 63–64.
func TestMissingForeignFunctionNamesItsSource(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	directory := t.TempDir()
	input, program := filepath.Join(directory, "main.sec"), filepath.Join(directory, "program")
	if err := os.WriteFile(input, []byte("module main\n\n@link_name(\"no_such_function\")\nunsafe extern \"C\" fn Missing(value: c::int) c::int\n\nfn Use() int {\n    unsafe {\n        return int(Missing(3))\n    }\n}\n\nfn main() int {\n    return Use()\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, []byte("previous"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLIForDiagnostics(t, "build", input, "-o", program)
	if code != 5 || !strings.Contains(stderr, "S1263") || !strings.Contains(stderr, `"no_such_function"`) || !strings.Contains(stderr, "Missing") || !strings.Contains(stderr, "main.sec:4:") || !strings.Contains(stderr, "main::Use()") {
		t.Fatal(code, stderr)
	}
	if data, _ := os.ReadFile(program); string(data) != "previous" {
		t.Fatal("the previous program was replaced")
	}
}

// Every Variant has its own plan, link and program.
// Rules: rules/compiler/linking.md — §§ 16, 67.
func TestVariantsLinkIndependently(t *testing.T) {
	root, _, tool := buildCLIProject(t)
	if output, err := runBuildCLIInDirectory(t, root, "worker", "--clang", tool, "--keep-link-plan"); err != nil {
		t.Fatal(output, err)
	}
	plans := map[string]linking.LinkPlanReport{}
	for _, name := range []string{"first", "second"} {
		artifact := filepath.Join(root, "bin", "worker", name, "debug", "worker")
		plans[name] = readLinkPlan(t, artifact+".link.json")
		if plans[name].Variant != name || plans[name].Driver.Origin != "--clang" {
			t.Fatal(plans[name])
		}
		if info, err := os.Stat(artifact); err != nil || info.Mode()&0o100 == 0 {
			t.Fatal(info, err)
		}
	}
	if plans["first"].Fingerprint == plans["second"].Fingerprint {
		t.Fatal("two Variants share one link plan")
	}
}
