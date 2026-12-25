package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestAsmLocalFormsCLI checks mandatory unsafe and Sec-return requirements
// while output-free asm remains a normal fallthrough statement.
// Rules: rules/platform/inline_assembly.md §§11–12,30,42,64–66.
func TestAsmLocalFormsCLI(t *testing.T) {
	_, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/platform/asm_local_forms.sec", "--target", "linux-amd64")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	artifact := filepath.Join(t.TempDir(), "invalid.ir")
	_, stderr, code = runCLIForDiagnostics(t, "emit-ir", "../../testdata/platform/asm_local_forms_invalid.sec", "--target", "linux-amd64", "-o", artifact, "--diagnostic-format=json")
	if code != 3 || decodeOccurrenceDocument(t, stderr).Summary.Errors != 2 ||
		!strings.Contains(stderr, "function MissingReturn must return int32") || !strings.Contains(stderr, "S1241") {
		t.Fatalf("%d %s", code, stderr)
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatalf("invalid asm produced an artifact: %v", err)
	}
}

// TestAsmLocalFormsLLVM proves observable no-output instructions and real
// local control flow/directives survive the complete source-to-LLVM path.
// Rules: rules/platform/inline_assembly.md §§3,11,42,64–66,87–88.
func TestAsmLocalFormsLLVM(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/platform/asm_local_forms.sec", "--target", "linux-amd64", "-o", "-")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	for _, want := range []string{
		`call void asm sideeffect "nop", ""`,
		`call void asm sideeffect "nop", "{rdi}"`,
		`call void asm sideeffect "nop", "~{memory}"`,
		`1:\0Atestq %rax, %rax\0Ajz 2f\0Adecq %rax\0Ajmp 1b\0A.p2align 2\0A2:`,
		`"={rax},{rdi},~{flags}"`,
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("missing %s:\n%s", want, stdout)
		}
	}
	if strings.Count(stdout, " asm sideeffect ") != 5 {
		t.Fatalf("asm omitted or duplicated:\n%s", stdout)
	}
}

// TestAsmLocalFormsRuns checks real assembler approval of local .p2align and
// numeric forward/backward labels, including zero and several loop steps.
// Rules: rules/platform/inline_assembly.md §§3,11,42,64–66,87–88.
func TestAsmLocalFormsRuns(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("linux/amd64 machine code")
	}
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/platform/asm_local_forms.sec"); err != nil {
		t.Fatal(err)
	}
}
