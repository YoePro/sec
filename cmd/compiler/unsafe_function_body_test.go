package main

import (
	"strings"
	"testing"
)

// rules/memory/unsafe.md §7(1–5): all frontend gates must reject implicit
// unsafe permission in a callable body, before producing backend output.
func TestUnsafeFunctionBodyDiagnosticsCLI(t *testing.T) {
	for _, fixture := range []string{"raw_pointer_unsafe_body_invalid.sec", "unsafe_function_asm_invalid.sec"} {
		for _, command := range []string{"sema", "analyse", "emit-ir", "emit-llvm", "emit-sec-mlir", "emit-mlir"} {
			args := []string{command, "../../testdata/tooling/" + fixture, "--diagnostic-format=json"}
			if command != "sema" && command != "analyse" {
				args = append(args, "-o", "-")
			}
			stdout, output, code := runCLIForDiagnostics(t, args...)
			doc := decodeOccurrenceDocument(t, output)
			if code != 3 || stdout != "" || doc.Summary.Errors != 1 || len(doc.Occurrences) != 1 {
				t.Fatalf("%s: code=%d stdout=%q diagnostics=%s", command, code, stdout, output)
			}
		}
	}
	_, output, code := runCLIForDiagnostics(t, "sema", "../../testdata/tooling/unsafe_callable_body_valid.sec")
	if code != 0 {
		t.Fatalf("explicit contexts: code=%d %s", code, output)
	}
}

// The named output is returned inside its explicit block, but its uint
// inputs and int output are target-sized: Sema reports S1207 for each
// (inline_assembly.md § 25, enforced since 2026-12-18), so emit-llvm emits
// nothing. The sec.asm verifier refuses the same operands on the track.
// Rules: rules/memory/unsafe.md — §7(1–3);
// rules/platform/inline_assembly.md — §§ 25, 30;
// rules/compiler/compiler_pipeline.md — §32(2–4).
func TestUnsafeNamedAsmOutputCLI(t *testing.T) {
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/codegen/unsafe_named_asm_output.sec", "--target", "linux-amd64", "-o", "-")
	if code != 3 || stdout != "" || strings.Count(stderr, "S1207") != 5 || !strings.Contains(stderr, "asm input rax cannot use target-sized uint as a direct register operand at ../../testdata/codegen/unsafe_named_asm_output.sec:9:9") {
		t.Fatal(code, stdout, stderr)
	}
}
