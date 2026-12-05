package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// A value-position match whose continuing arm yields no value, with no other
// diagnostic explaining it, reports the registered S1283 with help.
// Rules: rules/control-flow/flowcontrol_match.md — § 20(1)–(3), § 39(2);
// rules/tooling/diagnostics.md — § 12 "Diagnostic registry".
func TestMatchExpressionWithoutValueHasRegisteredID(t *testing.T) {
	source := "module main\n\nenum Direction {\n    North,\n}\n\nfn F(d: Direction) int {\n    return match d {\n        _ => 1\n    }\n}\n"
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse: %v", p.Errors())
	}
	// Recovery can leave an arm without a result body; model that directly.
	var match *ast.MatchExpression
	for _, statement := range program.Statements {
		if function, ok := statement.(*ast.FunctionDeclaration); ok {
			match = function.Body.Statements[0].(*ast.ReturnStatement).Value.(*ast.MatchExpression)
		}
	}
	match.Arms[0].Body = nil
	errors := NewAnalyzer().Analyze(program)
	if len(errors) != 1 || errors[0].ID != diagnostics.MatchExpressionWithoutValue || errors[0].Help == "" ||
		errors[0].Message != "match expression must produce a value" {
		t.Fatalf("want one S1283 with help, got %+v", errors)
	}
	if definition, ok := diagnostics.Lookup(diagnostics.MatchExpressionWithoutValue); !ok || definition.Name != "control-flow.match-expression-without-value" {
		t.Fatalf("S1283 is not registered: %+v", definition)
	}
}

// When an arm already reported its own error, the match does not add the
// dependent "must produce a value" diagnostic.
// Rules: rules/control-flow/flowcontrol_match.md — § 39(2).
func TestMatchExpressionWithoutValueIsNotACascade(t *testing.T) {
	source := `
module main

fn Find() Option[int] {
	return None
}

fn Has() int {
	let found := Find()
	return match found {
		Some(_) => Ok(true)
		None    => Ok(false)
	}
}
`
	for _, err := range analyzeSourceRaw(t, source) {
		if strings.Contains(err.Message, "must produce a value") {
			t.Fatalf("cascade diagnostic reported: %+v", err)
		}
	}
}
