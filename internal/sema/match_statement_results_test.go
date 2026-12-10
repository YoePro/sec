package sema

import (
	"os"
	"sec/internal/lexer"
	"sec/internal/parser"
	"testing"

	"sec/internal/diagnostics"
)

// TestStatementMatchResultsRequireHandling checks that a statement arm cannot
// hide a must-use Result returned by an ordinary call or carrier constructor.
// Rules: rules/control-flow/flowcontrol_match.md §19(2)-(6);
// rules/control-flow/discard.md §§10-11,14.
func TestStatementMatchResultsRequireHandling(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/match_statement_results_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	analyzer := NewAnalyzer()
	analyzer.SetDiagnosticRules(diagnostics.RulePolicy{
		"ownership.unhandled-must-use-result": "off",
		"ownership.non-discardable-value":     "off",
		"ownership.implicit-discarded-result": "off",
	})
	errors := analyzer.Analyze(program)
	if len(errors) != 12 {
		t.Fatalf("want 12 mandatory result errors, got %+v", errors)
	}
	for _, err := range errors {
		if (err.ID != diagnostics.UnhandledMustUseResult && err.ID != diagnostics.NonDiscardableValue) || err.Help == "" {
			t.Errorf("missing registered must-use error: %+v", err)
		}
	}
}

// TestStatementMatchResultsShareDiscardPolicy verifies that loop/backedge
// visits never diagnose ordinary ignored calls, even with a legacy error
// policy. Value/return arms and voluntary discard retain their semantics.
// Rules: rules/control-flow/flowcontrol_match.md §19(2)-(6);
// rules/control-flow/discard.md §§10-13,38.
func TestStatementMatchResultsShareDiscardPolicy(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/match_statement_results_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		for _, level := range []string{"default", "off", "warning", "error"} {
			t.Run(string(depth)+"/"+level, func(t *testing.T) {
				p := parser.New(lexer.New(source))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithDepth(depth)
				if level != "default" {
					a.SetDiagnosticRules(diagnostics.RulePolicy{"ownership.implicit-discarded-result": level})
				}
				for repeat := 0; repeat < 2; repeat++ {
					if errors := a.Analyze(program); len(errors) != 0 {
						t.Fatal(errors)
					}
					if facts := a.Warnings(); len(facts) != 0 {
						t.Fatalf("ordinary match-arm call diagnosed: %+v", facts)
					}
				}
			})
		}
	}
}
