package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSelectPreparationCLILoweringBoundary preserves a named capability failure
// and source position without emitting partial IR from a valid source select.
// Rules: rules/compiler/semantic_ir.md — §80(11–12);
// rules/compiler/compiler_pipeline.md — §§32–34.
func TestSelectPreparationCLILoweringBoundary(t *testing.T) {
	file := filepath.Join(t.TempDir(), "select.sec")
	source := "module main\nfn Probe() void {\n    select {\n        after 1<selecttick> => {}\n    }\n}\n"
	if err := os.WriteFile(file, []byte(source+"\n"+selectDurationUnits(t)), 0600); err != nil {
		t.Fatal(err)
	}
	output, stderr, code := runCLIForDiagnostics(t, "emit-ir", file, "-o", "-")
	if code != 4 || output != "" || !strings.Contains(stderr, "unsupported-lowering") || !strings.Contains(stderr, "select [after]") || !strings.Contains(stderr, file+":3:5") {
		t.Fatalf("select lost its source/capability boundary: code=%d stdout=%q stderr=%q", code, output, stderr)
	}
	if strings.Contains(stderr, "*ast.") {
		t.Fatal("internal AST type escaped into diagnostic", stderr)
	}
}
