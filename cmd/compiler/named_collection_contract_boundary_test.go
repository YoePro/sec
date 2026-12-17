package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Unsupported ownership or equality must reject legal collection conversions
// on every emission route, before publication of a partially validated value.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§16,25;
// rules/compiler/compiler_pipeline.md — §§32–34,58(3).
func TestNamedCollectionContractFamilyBoundary(t *testing.T) {
	template, err := os.ReadFile("../../testdata/semantic_ir/named_collection_contract_matrix.sec.in")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, prelude, carrier, value, want string }{
		{"text", "", "string[2]", "value", "semantic equality"},
		{"nested", "type Row int[2]", "Row[2]", "value", "semantic equality"},
		{"struct", "type Point struct { x: int }", "Point[2]", "value", "semantic equality"},
		{"decimal", "", "decimal[2]", "value", "semantic equality"},
		{"nominal text", "type Text string", "Text[2]", "value", "semantic equality"},
		{"nominal bool", "type Flag bool", "Flag[2]", "value", "semantic equality"},
		{"dynamic", "", "int[]", "<-value", "constrained int[] carrier"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "main.sec")
			input := strings.NewReplacer("$PRELUDE", tt.prelude, "$CARRIER", tt.carrier, "$CONTRACTS", "unique", "$VALUE", tt.value).Replace(string(template))
			if err := os.WriteFile(source, []byte(input), 0o600); err != nil {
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
				if code != 4 || stdout != "" || doc.Summary.Errors != 1 {
					t.Fatalf("%s: %d %s %s", command, code, stdout, stderr)
				}
				want := tt.want
				if tt.name == "dynamic" && command == "emit-llvm" {
					// The native entry stops at its earlier owner type gate,
					// before the named conversion plan can be consumed.
					want = "dynamic array type int[]"
				}
				failures := 0
				for _, failure := range doc.Occurrences {
					// The valid naked conversion retains its A2011 advisory.
					if failure.Severity != "error" {
						continue
					}
					failures++
					if failure.Arguments["category"] != "unsupported-lowering" || failure.Arguments["diagnostic_class"] != "compiler-capability" || failure.Primary == nil || failure.Primary.Span.Start.Line == 0 || failure.Primary.Span.Start.Column == 0 || len(failure.Help) == 0 || !strings.Contains(failure.Message.Text, want) {
						t.Fatalf("%s: %+v", command, failure)
					}
				}
				if failures != 1 {
					t.Fatalf("missing capability failure: %s", stderr)
				}
				contents, err := os.ReadFile(output)
				if err != nil || string(contents) != "existing output" {
					t.Fatalf("changed output: %q %v", contents, err)
				}
			}
		})
	}
}
