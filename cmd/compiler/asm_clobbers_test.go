package main

import (
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestAsmExplicitClobbersLLVM checks the final LLVM contract produced from Sec
// source, independently of the schema-20 printer and its production helpers.
// No defaults, output-register clobbers or mnemonic-based sets may be inserted.
// Rules: rules/platform/inline_assembly.md §§37–40; compiler/compiler_pipeline.md §32.
func TestAsmExplicitClobbersLLVM(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-llvm",
		"../../testdata/platform/asm_explicit_clobbers.sec", "--target", "linux-amd64", "-o", "-")
	if code != 0 {
		t.Fatalf("emit-llvm: %d %s", code, stderr)
	}
	// Each full constraint string is an oracle: substring checks could miss
	// added rcx/r11/flags defaults before or after an otherwise correct list.
	pattern := regexp.MustCompile(`asm sideeffect(?: [a-z_]+)* "[^"]*", "([^"]*)"`)
	want := map[string]int{
		"":              2,
		"={eax}":        1,
		"={eax},~{rcx}": 1,
		"={eax},~{r11},~{memory},~{rcx},~{flags}": 1,
	}
	matches := pattern.FindAllStringSubmatch(stdout, -1)
	if len(matches) != 5 {
		t.Fatalf("want five observable asm operations, got %d:\n%s", len(matches), stdout)
	}
	for _, match := range matches {
		if want[match[1]] == 0 {
			t.Fatalf("unexpected/duplicate constraints %q:\n%s", match[1], stdout)
		}
		want[match[1]]--
	}
	for constraint, missing := range want {
		if missing != 0 {
			t.Fatalf("missing constraints %q: %d", constraint, missing)
		}
	}
	if strings.Contains(stdout, "~{dirflag}") || strings.Contains(stdout, "~{fpsr}") {
		t.Fatal("implicit target clobbers reached LLVM")
	}
}

// TestAsmExplicitClobbersRuns exercises the same declared contracts through
// object emission and linking; clobbers affect register allocation, not the
// low-level Sec output value or the enclosing function's return convention.
// Rules: rules/platform/inline_assembly.md §§30,37–40; compiler/compiler_pipeline.md §32.
func TestAsmExplicitClobbersRuns(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("fixture executes linux/amd64 machine code")
	}
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/platform/asm_explicit_clobbers.sec"); err != nil {
		t.Fatal(err)
	}
}
