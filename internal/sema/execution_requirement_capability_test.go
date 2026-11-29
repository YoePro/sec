package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// A recognized explicit requirement must never reach old callable semantics as
// an empty/inferred contract. A clause on an interface member keeps a
// capability identity, not a source error; function-type clauses are part of
// the type and body-bearing function and lambda clauses are verified
// contracts (MD-138 § 24A(5), (7)).
// Reanalysis must retain that boundary without stale successful facts.
// Rules: rules/concurrency/cancellation.md — §24A(5)–(9);
// rules/compiler/compiler_pipeline.md — §32(2)–(4).
func TestExecutionRequirementCapabilityBoundary(t *testing.T) {
	data, err := os.ReadFile("../../testdata/parser/execution_requirements.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "execution_requirements.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	for attempt := 0; attempt < 2; attempt++ {
		errors := a.Analyze(program)
		if len(errors) != 1 {
			t.Fatalf("%d errors, want the one interface-member contract boundary: %v", len(errors), errors)
		}
		for _, err := range errors {
			if err.ID != diagnostics.CompilerCapabilityUnavailable || !strings.Contains(err.Error(), "explicit execution requirements on this declaration form") {
				t.Fatal(err)
			}
		}
	}
}
