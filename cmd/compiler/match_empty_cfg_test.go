package main

import (
	"strings"
	"testing"
)

// TestEmptyMatchCFGCompilerInspection sends empty/initialized subjects and
// guarded empty/catch-all arms through the compiler's canonical IR and dialect
// inspection endpoints. Physical P17 storage lowering retains its own owner.
// Rules: rules/control-flow/flowcontrol_match.md §§3–5,11,17,34;
// rules/compiler/compiler_pipeline.md §§32–34.
func TestEmptyMatchCFGCompilerInspection(t *testing.T) {
	for _, command := range []string{"emit-ir", "emit-sec-mlir"} {
		output, diagnostics, code := runCLIForDiagnostics(t, command, "../../testdata/control_flow/match_empty/valid.sec")
		if code != 0 {
			t.Fatal(command, code, diagnostics)
		}
		marker := "match_initialization"
		if command == "emit-sec-mlir" {
			marker = "sec.storage.is_empty"
		}
		if !strings.Contains(output, marker) {
			t.Fatalf("%s lost %s", command, marker)
		}
	}
}
