package main

import (
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/ast"
)

// Implicit core loaded for an editor document is production source only:
// core's own *_test.sec files belong to an explicit test compilation, as in
// the CLI, so their test declarations never reach production analysis.
// Rules: rules/tooling/testing.md — §§4.3–4.4,28.4; rules/library/core-library.md.
func TestLSPImplicitCoreExcludesCoreTests(t *testing.T) {
	matches, _ := filepath.Glob("../../sec/core/*_test.sec")
	if len(matches) == 0 {
		t.Skip("no core test sources in this checkout")
	}
	program := &ast.Program{}
	resolveCoreSources(program, filepath.Join(t.TempDir(), "main.sec"))
	if len(program.SourceProvenance) == 0 {
		t.Fatal("core was not loaded")
	}
	for path := range program.SourceProvenance {
		if strings.HasSuffix(path, "_test.sec") {
			t.Fatalf("core test source loaded into production analysis: %s", path)
		}
	}
}
