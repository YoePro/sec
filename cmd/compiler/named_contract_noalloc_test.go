package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/testsupport"
)

// Each represented predicate family reuses canonical allocation/effect proofs
// and selected target widths. @noAlloc cannot be manufactured by contract
// lowering; no-panic scalar/text checks use handled Result failure edges.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§14–17,22,33;
// rules/memory/allocation.md — §§24,29.
func TestNamedContractTargetNoAlloc(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	fixture := "../../testdata/build/native/named_contract_noalloc.sec"
	for _, target := range []struct {
		name  string
		width uint16
	}{{"linux-amd64", 64}, {"linux-armv7", 32}} {
		t.Run(target.name, func(t *testing.T) {
			stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", fixture, "--target", target.name, "--json", "-o", "-")
			if code != 0 {
				t.Fatalf("emit-ir: %d %s", code, stderr)
			}
			module, err := semantic.Deserialize([]byte(stdout))
			if err != nil {
				t.Fatal(err)
			}
			if module.PointerWidthBits != target.width {
				t.Fatalf("wrong target width: %d", module.PointerWidthBits)
			}
			checks := 0
			for _, fn := range module.Functions {
				if !strings.HasPrefix(fn.Name, "Check") {
					continue
				}
				checks++
				if !fn.NoAlloc || fn.MayAllocate != "allocation-free" || fn.RequiresAllocationContext {
					t.Fatalf("lost allocation proof: %+v", fn)
				}
				if fn.Name != "CheckDistinct" && !fn.NoPanic {
					t.Fatalf("lost no-panic proof: %s", fn.Name)
				}
			}
			if checks != 17 {
				t.Fatalf("predicate functions: %d", checks)
			}
			if _, err := semantic.Serialize(module); err != nil {
				t.Fatal(err)
			}
			if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", fixture, "--target", target.name, "-o", "-"); code != 0 {
				t.Fatalf("LLVM emission: %d %s", code, stderr)
			}
		})
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, fixture); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("noalloc native matrix: %v", err)
	}
}

// Unsupported no-panic equality traversal stops at a source-located capability
// gate, before an internal verifier failure or output replacement.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§16,22,33.
func TestNamedContractNoPanicUniqueBoundary(t *testing.T) {
	data, err := os.ReadFile("../../testdata/build/native/named_contract_noalloc.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(string(data), "@noAlloc\nfn CheckDistinct", "@noAlloc\n@noPanic\nfn CheckDistinct", 1)
	dir := t.TempDir()
	input := filepath.Join(dir, "main.sec")
	output := filepath.Join(dir, "output")
	if err := os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"emit-ir", "emit-sec-mlir", "emit-llvm"} {
		if err := os.WriteFile(output, []byte("existing output"), 0600); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, code := runCLIForDiagnostics(t, command, input, "-o", output, "--diagnostic-format=json")
		if code != 4 || stdout != "" {
			t.Fatalf("%s: %d %s %s", command, code, stdout, stderr)
		}
		doc := decodeOccurrenceDocument(t, stderr)
		if len(doc.Occurrences) != 1 {
			t.Fatal(stderr)
		}
		item := doc.Occurrences[0]
		if !strings.Contains(item.Message.Text, "unique contract under @noPanic") || item.Primary == nil || item.Primary.Span.Start.Line == 0 || len(item.Help) == 0 || item.Arguments["diagnostic_class"] != "compiler-capability" {
			t.Fatal(stderr)
		}
		preserved, err := os.ReadFile(output)
		if err != nil || string(preserved) != "existing output" {
			t.Fatalf("changed output: %s %v", preserved, err)
		}
	}
}
