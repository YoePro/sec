package main

import (
	"encoding/json"
	"os"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Rules: rules/tooling/diagnostics.md §§9,14,21(2a),21(7)-(10).
func TestDeadStoresLSP(t *testing.T) {
	const file = "../../testdata/tooling/dead_store_invalid.sec"
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), file))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	failures := sema.NewAnalyzer().Analyze(program)
	if len(failures) != 7 {
		t.Fatal(failures)
	}
	for _, failure := range failures {
		value := semaDiagnostic(failure, 1, string(data))
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var got diagnostic
		if err := json.Unmarshal(encoded, &got); err != nil {
			t.Fatal(err)
		}
		if got.Code != diagnostics.DeadStore || got.Severity != 1 || got.Data.Class != diagnostics.ClassSource ||
			got.Data.Arguments["binding"] == "" || len(got.RelatedInformation) != 1 || got.RelatedInformation[0].Message != "overwriting assignment" ||
			got.Range.Start.Line != failure.Line-1 {
			t.Fatal(got)
		}
	}
}
