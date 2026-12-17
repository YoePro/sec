package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A legal string family outside the represented predicate plan must fail at
// the shared capability boundary, with stable diagnostics and no output change.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§14–16,30;
// rules/compiler/compiler_pipeline.md — §§32–34,58(3).
func TestNamedStringContractFamilyBoundary(t *testing.T) {
	template, err := os.ReadFile("../../testdata/semantic_ir/named_string_contract_boundary.sec.in")
	if err != nil {
		t.Fatal(err)
	}
	for _, contracts := range []string{`in ["a", "bb"]`, `in ["a", "bb"] minLen 1`} {
		t.Run(contracts, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "main.sec")
			if err := os.WriteFile(source, []byte(strings.Replace(string(template), "$CONTRACTS", contracts, 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, stderr, code := runCLIForDiagnostics(t, "check", source); code != 0 {
				t.Fatalf("valid source: %d %s", code, stderr)
			}
			for _, command := range []string{"emit-ir", "emit-sec-mlir", "emit-llvm"} {
				output := filepath.Join(dir, "output")
				if err := os.WriteFile(output, []byte("existing output"), 0o600); err != nil {
					t.Fatal(err)
				}
				stdout, stderr, code := runCLIForDiagnostics(t, command, source, "-o", output, "--diagnostic-format=json")
				doc := decodeOccurrenceDocument(t, stderr)
				if code != 4 || stdout != "" || len(doc.Occurrences) != 1 {
					t.Fatalf("%s: %d %s %s", command, code, stdout, stderr)
				}
				failure := doc.Occurrences[0]
				if failure.Arguments["category"] != "unsupported-lowering" || failure.Arguments["diagnostic_class"] != "compiler-capability" || failure.Primary == nil || failure.Primary.Span.Start.Line == 0 || failure.Primary.Span.Start.Column == 0 || len(failure.Help) == 0 || !strings.Contains(failure.Message.Text, "string contract family") {
					t.Fatalf("%s: %+v", command, failure)
				}
				contents, err := os.ReadFile(output)
				if err != nil || string(contents) != "existing output" {
					t.Fatalf("changed output: %q %v", contents, err)
				}
			}
		})
	}
}
