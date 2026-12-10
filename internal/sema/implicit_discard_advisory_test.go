package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestImplicitDiscardedResultPolicy checks that ordinary ignored calls and
// constructions remain undiagnosed at every depth and legacy policy severity,
// including repeated analysis, loops, defer and optional explicit discard.
// Rules: rules/control-flow/discard.md — §§10–13,37–38;
// rules/tooling/diagnostics.md — §18.
func TestImplicitDiscardedResultPolicy(t *testing.T) {
	source, err := os.ReadFile("../../testdata/tooling/implicit_discard.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for _, level := range []string{"default", "off", "info", "warning", "error"} {
			p := parser.New(lexer.NewWithFile(string(source), "implicit.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithDepth(depth)
			if level != "default" {
				a.SetDiagnosticRules(diagnostics.RulePolicy{"ownership.implicit-discarded-result": level})
			}
			for attempt := 0; attempt < 2; attempt++ {
				if errors := a.Analyze(program); len(errors) != 0 {
					t.Fatalf("%s/%s: ordinary ignored result rejected: %+v", depth, level, errors)
				}
				if facts := a.Warnings(); len(facts) != 0 {
					t.Fatalf("%s/%s: retired advisory emitted: %+v", depth, level, facts)
				}
			}
		}
	}
}

// TestImplicitDiscardPolicyKeepsMustUseErrors checks that mandatory Result
// obligations cannot be suppressed and invalid calls do not produce advice.
// Rules: rules/control-flow/discard.md — §§12–13,38.
func TestImplicitDiscardPolicyKeepsMustUseErrors(t *testing.T) {
	source, err := os.ReadFile("../../testdata/tooling/implicit_discard_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, level := range []string{"off", "info", "warning", "error"} {
		p := parser.New(lexer.New(string(source)))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzer()
		a.SetDiagnosticRules(diagnostics.RulePolicy{"ownership.implicit-discarded-result": level, "ownership.unhandled-must-use-result": "off"})
		errors := a.Analyze(program)
		count := 0
		constructionRejected := false
		for _, err := range errors {
			constructionRejected = constructionRejected || strings.Contains(err.Message, "fallible init with construction error")
			if err.ID == diagnostics.UnhandledMustUseResult {
				count++
			}
			if err.ID == diagnostics.ImplicitDiscardedResult {
				t.Fatalf("invalid call got advisory: %+v", err)
			}
		}
		if count != 2 || !constructionRejected {
			t.Fatalf("%s suppressed must-use errors: %v", level, errors)
		}
		for _, warning := range a.Warnings() {
			if warning.ID == diagnostics.ImplicitDiscardedResult {
				t.Fatal(warning)
			}
		}
	}
}
