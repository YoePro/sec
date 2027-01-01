package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// MD-137: a Sema-valid nonempty set literal stops Semantic IR at a named
// boundary located at the literal (its collection-growth allocation has no
// preserving representation yet, or the set literal construction boundary),
// never a generic expression error or a silently different construction.
// Rules: rules/collections/collections.md — §15.1A; rules/tooling/diagnostics.md — capability boundaries.
func TestSetLiteralConstructionIRBoundary(t *testing.T) {
	source := "module main\n\nfn main() int {\n    let s := { 1, 2 }\n    discard s\n    return 0\n}\n"
	parsed := parser.New(lexer.NewWithFile(source, "set.sec")).Parse()
	a := sema.NewAnalyzer()
	a.AssumeAllocationPolicy("hosted")
	if errs := a.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	_, err := Build(parsed.Program, a, BuildOptions{RequestedModule: "main", SourceFiles: []string{"set.sec"}, MaxPackage: 19})
	if err == nil || !strings.Contains(err.Error(), "set.sec:4:14") ||
		!strings.Contains(err.Error(), "set literal construction") && !strings.Contains(err.Error(), "allocation lowering is unsupported") {
		t.Fatalf("want a named boundary at the set literal, got %v", err)
	}
}
