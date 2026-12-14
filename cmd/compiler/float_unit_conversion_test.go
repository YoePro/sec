package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFloatingUnitConversionLoweringGate keeps accepted Sema plans from
// silently disappearing in any output pipeline: a proven floating unit
// conversion is the explicit sec.unit.convert with its plan, and a fixture
// that still needs an unsupported quantity form (a constrained named
// quantity) stops with an unsupported-lowering diagnostic and no output.
// Rules: rules/corrections/applied/semantic-ir-units-correction-20260818.md — Erasure boundary;
// rules/compiler/semantic_ir.md — § 20(4)-(6).
func TestFloatingUnitConversionLoweringGate(t *testing.T) {
	file := "../../testdata/sema/float_unit_conversion/valid.sec"
	_, output, code := runCLIForDiagnostics(t, "sema", file, "--diagnostic-format=json")
	if code != 0 {
		t.Fatal(code, output)
	}
	for _, command := range []string{"emit-ir", "emit-llvm", "emit-sec-mlir", "emit-mlir"} {
		stdout, output, code := runCLIForDiagnostics(t, command, file, "-o", "-", "--diagnostic-format=json")
		doc := decodeOccurrenceDocument(t, output)
		if code != 4 || doc.Summary.Errors != 1 || stdout != "" {
			t.Fatal(command, code, stdout, output)
		}
		if doc.Occurrences[0].Arguments["category"] != "unsupported-lowering" {
			t.Fatal(doc)
		}
	}
	source := `module main
unit FloatSource physical
unit FloatTarget physical
impl <FloatSource> {
 Dimension: [length^1]
 Kind: length
 Scale: 2
}
impl <FloatTarget> {
 Dimension: [length^1]
 Kind: length
 Scale: 1
}
fn Guarded(value: float64<FloatSource>) float64<FloatTarget> {
 if value >= -1g && value <= 1g {
  return value
 }
 return 0
}
fn main() int {
 discard Guarded(0.5)
 return 0
}
`
	path := filepath.Join(t.TempDir(), "main.sec")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, output, code := runCLIForDiagnostics(t, "emit-sec-mlir", path, "-o", "-", "--diagnostic-format=json")
	if code != 0 || !strings.Contains(stdout, `"sec.unit.convert"`) || !strings.Contains(stdout, `proof = "floating-value-range"`) || !strings.Contains(stdout, `factor = "2"`) {
		t.Fatal(code, stdout, output)
	}
}
