package sema

import (
	"os"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// Native interface execution clauses are active contracts, not implementation
// capability errors. Reanalysis completes conformance without stale summaries.
// Rules: rules/concurrency/cancellation.md — §24A(5)–(9);
// rules/compiler/compiler_pipeline.md — §32(2)–(4).
func TestExecutionRequirementCapabilityBoundary(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/interface_execution_requirements/valid/main.sec")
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
		if errors := a.Analyze(program); len(errors) != 0 {
			t.Fatal(errors)
		}
	}
}
