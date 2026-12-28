package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAllocationLoweringSelectionCLI distinguishes valid source from missing
// allocator routing and preserves an existing output file on every failing
// emit route; the hosted implicit context of runtime concatenation is routed,
// and so is a hosted owned Arena creation on the native routes, whose
// unchecked Result[Arena] local then stops at its variant destruction.
// Rules: rules/memory/allocation.md — §§25(5),26(1)–(3),28(4);
// rules/compiler/compiler_pipeline.md — §§32–34,58(3).
func TestAllocationLoweringSelectionCLI(t *testing.T) {
	for _, name := range []string{"domain", "backing", "context", "growth"} {
		file := "../../testdata/sema/allocation_lowering_" + name + "_valid.sec"
		if _, stderr, code := runCLIForDiagnostics(t, "check", file, "--diagnostic-format=json"); code != 0 {
			t.Fatal(name, code, stderr)
		}
		for _, command := range []string{"emit-ir", "emit-sec-mlir", "emit-llvm", "emit-mlir"} {
			path := filepath.Join(t.TempDir(), "output")
			if err := os.WriteFile(path, []byte("existing output"), 0600); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, code := runCLIForDiagnostics(t, command, file, "-o", path, "--diagnostic-format=json")
			// The hosted implicit context routes runtime try concatenation
			// (allocation.md § 28A(4)) and an owned Arena in a field is
			// destroyed by its plan, and a list grows as its T[] owner does
			// (layout.md § 21(7a)), so every route emits all three. Alloc
			// reaches verified Semantic IR and Sec MLIR (P19); its slice has
			// no physical form until MD-167.
			if name == "context" || name == "backing" || name == "growth" || name == "domain" && (command == "emit-ir" || command == "emit-sec-mlir") {
				if code != 0 {
					t.Fatal(command, name, code, stdout, stderr)
				}
				if contents, err := os.ReadFile(path); err != nil || string(contents) == "existing output" {
					t.Fatal(command, contents, err)
				}
				continue
			}
			doc := decodeOccurrenceDocument(t, stderr)
			if code != 4 || stdout != "" || len(doc.Occurrences) != 1 {
				t.Fatal(command, name, code, stdout, stderr)
			}
			failure := doc.Occurrences[0]
			if failure.Arguments["category"] != "unsupported-lowering" || !strings.Contains(failure.Message.Text, "alloc") || failure.Primary == nil || failure.Primary.Span.Start.Line == 0 {
				t.Fatal(failure)
			}
			contents, err := os.ReadFile(path)
			if err != nil || string(contents) != "existing output" {
				t.Fatal(contents, err)
			}
		}
	}
}
