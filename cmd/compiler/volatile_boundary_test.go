package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A valid volatile source reaches its explicit physical-plan gate rather than
// an ordinary ownership transfer or a partial MLIR output artifact.
// Rules: rules/memory/copy_move.md §19; rules/platform/volatile.md §§9–12;
// rules/compiler/compiler_pipeline.md §§32–34.
func TestVolatilePhysicalPlanBoundaryCLI(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sec", "platform"), 0700); err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile("../../testdata/semantic_ir/volatile_snapshot/register.sec")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "main.sec")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLIForDiagnostics(t, "check", path)
	if code != 0 {
		t.Fatalf("source rejected: %d %s", code, stderr)
	}
	inspection := filepath.Join(root, "out.ir")
	_, stderr, code = runCLIForDiagnostics(t, "emit-ir", path, "-o", inspection)
	if code != 0 {
		t.Fatalf("IR inspection: %d %s", code, stderr)
	}
	ir, err := os.ReadFile(inspection)
	if err != nil || !strings.Contains(string(ir), "volatile.read") || !strings.Contains(string(ir), "physical-plan=unverified") {
		t.Fatalf("missing inspectable volatile effects: %v %s", err, ir)
	}
	artifact := filepath.Join(root, "out.mlir")
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", path, "-o", artifact)
	if code == 0 || stdout != "" || !strings.Contains(stderr, "volatile.read needs a verified physical volatile access plan") {
		t.Fatalf("emission: %d %s %s", code, stdout, stderr)
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatalf("partial artifact: %v", err)
	}
}

// Every volatile access of the source is one volatile load or store of the
// program, also in a loop, repeated with the same value or discarded.
// Rules: rules/platform/volatile.md §§14–15,20–25,48.
func TestVolatileAccessesReachLLVM(t *testing.T) {
	if os.Getenv("SEC_MLIR_BIN") == "" {
		t.Skip("SEC_MLIR_BIN is not set")
	}
	path := filepath.Join("..", "..", "testdata", "build", "native", "volatile_access.sec")
	output := filepath.Join(t.TempDir(), "out.ll")
	_, stderr, code := runCLIForDiagnostics(t, "emit-llvm", path, "-o", output)
	if code != 0 {
		t.Fatalf("emit-llvm: %d %s", code, stderr)
	}
	text, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if reads, writes := strings.Count(string(text), "load volatile"), strings.Count(string(text), "store volatile"); reads != 10 || writes != 11 {
		t.Fatalf("%d volatile loads and %d volatile stores", reads, writes)
	}
}
