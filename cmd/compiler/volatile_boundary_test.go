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

// A conditional read stays on its own path, ordinary stores around a volatile
// write stay ordinary, and neither gains a fence, an atomic operation or a
// runtime call.
// Rules: rules/platform/volatile.md §§18,22,25–28,43.
func TestVolatileAccessAddsNoOtherSemantics(t *testing.T) {
	if os.Getenv("SEC_MLIR_BIN") == "" {
		t.Skip("SEC_MLIR_BIN is not set")
	}
	output := filepath.Join(t.TempDir(), "out.ll")
	_, stderr, code := runCLIForDiagnostics(t, "emit-llvm", filepath.Join("..", "..", "testdata", "build", "native", "volatile_boundaries.sec"), "-o", output)
	if code != 0 {
		t.Fatalf("emit-llvm: %d %s", code, stderr)
	}
	text, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	body := func(name string) string {
		_, after, found := strings.Cut(string(text), "@"+name+"(")
		body, _, closed := strings.Cut(after, "\n}")
		if !found || !closed {
			t.Fatalf("no function %s in\n%s", name, text)
		}
		for _, foreign := range []string{"fence", "atomic", "cmpxchg", "call ", "asm"} {
			if strings.Contains(body, foreign) {
				t.Errorf("%s contains %q:\n%s", name, foreign, body)
			}
		}
		return body
	}
	conditional := body("sec_fn_0")
	if branch, read := strings.Index(conditional, "br i1"), strings.Index(conditional, "load volatile"); branch < 0 || read < branch || strings.Count(conditional, "load volatile") != 1 {
		t.Errorf("the conditional read left its path:\n%s", conditional)
	}
	plain := body("sec_fn_1")
	first, access, last := strings.Index(plain, "store i32 1"), strings.Index(plain, "store volatile i32 2"), strings.Index(plain, "store i32 3")
	if first < 0 || access < first || last < access || strings.Count(plain, "volatile") != 1 {
		t.Errorf("ordinary stores changed around the volatile write:\n%s", plain)
	}
}
