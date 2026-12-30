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

// TestAsmScalarFloatDiagnosticsCLI reports incompatible scalar classes before
// any IR artifact is produced, using the same Sema facts as the language server.
// Rules: rules/platform/inline_assembly.md §§18–24,26,28–31.
func TestAsmScalarFloatDiagnosticsCLI(t *testing.T) {
	artifact := filepath.Join(t.TempDir(), "invalid.mlir")
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir",
		"../../testdata/platform/asm_scalar_floats_invalid.sec", "--target", "linux-amd64", "-o", artifact,
		"--diagnostic-format=json")
	if code != 3 || stdout != "" {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	doc := decodeOccurrenceDocument(t, stderr)
	if doc.Summary.Errors != 7 || strings.Count(stderr, `"S1207"`) != 6 || strings.Count(stderr, `"S1332"`) != 1 {
		t.Fatal(stderr)
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatalf("invalid asm emitted an artifact: %v", err)
	}
}

// TestAsmScalarFloatsLLVM preserves f32/f64 and their fixed registers through
// the single lowering track without integer bridges or implicit widening.
// Rules: rules/platform/inline_assembly.md §§18–24,30–31; compiler/compiler_pipeline.md §32.
func TestAsmScalarFloatsLLVM(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-llvm",
		"../../testdata/platform/asm_scalar_floats.sec", "--target", "linux-amd64", "-o", "-")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	for _, want := range []string{
		`asm sideeffect "movss %xmm1, %xmm0; addss %xmm2, %xmm0", "={xmm0},{xmm1},{xmm2}"`,
		`asm sideeffect "movsd %xmm1, %xmm0; addsd %xmm2, %xmm0", "={xmm0},{xmm1},{xmm2}"`,
		`asm sideeffect "movss %xmm15, %xmm0", "={xmm0},{xmm15},~{xmm14}"`,
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("missing %s:\n%s", want, stdout)
		}
	}
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, " asm sideeffect ") && !strings.Contains(line, "call float ") && !strings.Contains(line, "call double ") {
			t.Fatalf("asm lost floating-point result type: %s", line)
		}
	}
}

// TestAsmScalarFloatsRuns checks actual scalar SSE execution, including the
// baseline register-bank boundary and an explicit XMM clobber.
// Rules: rules/platform/inline_assembly.md §§18–24,30–31,37–40.
func TestAsmScalarFloatsRuns(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("linux/amd64 machine code")
	}
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/platform/asm_scalar_floats.sec"); err != nil {
		t.Fatal(err)
	}
}
