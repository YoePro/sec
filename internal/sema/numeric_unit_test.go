package sema

import (
	"os"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// The shared evaluator folds both direct property reads and reads in executed
// function bodies to ordinary Option/string values; absence is never "".
// Rules: rules/library/core-library.md — §9.4(7); MD-150 §8(2–6).
func TestNumericUnitPropertyCTE(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/numeric_unit/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "numeric_unit.sec"))
	parsed := p.Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	a := NewAnalyzer()
	if errs := a.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	seen := map[string]bool{}
	for _, declaration := range a.ResolvedStaticDeclarations() {
		value, outcome := a.semanticCompileTimeConstant(declaration.Declaration.Value)
		if outcome != compileTimeEvaluated {
			t.Fatal(declaration.Name, "not constant")
		}
		switch declaration.Name {
		case "WeightUnit":
			if value.Aggregate == nil || value.Aggregate.Variant != "Some" || value.Aggregate.Payload.String != "g" {
				t.Fatal(value)
			}
		case "PlainUnit":
			if value.Aggregate == nil || value.Aggregate.Variant != "None" || value.Aggregate.Payload != nil {
				t.Fatal(value)
			}
		case "Observed":
			if value.String != "g" {
				t.Fatal(value)
			}
		default:
			t.Fatal("unexpected static", declaration.Name)
		}
		seen[declaration.Name] = true
	}
	if len(seen) != 3 {
		t.Fatal(seen)
	}
}

// Unit remains a numeric associated property, never an instance property or
// callable. Invalid uses do not acquire a successful constant fact.
// Rules: rules/library/core-library.md — §9.4(7); MD-150 §8(6).
func TestNumericUnitPropertyRejectsInvalidAccess(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/numeric_unit/access_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "access_invalid.sec"))
	parsed := p.Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	a := NewAnalyzer()
	errs := a.Analyze(parsed.Program)
	if len(errs) != 3 {
		t.Fatal(errs)
	}
	for _, diagnostic := range errs {
		if diagnostic.Line < 3 || diagnostic.Line > 5 {
			t.Fatal(diagnostic)
		}
	}
}
