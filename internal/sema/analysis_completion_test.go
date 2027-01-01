package sema

import (
	"context"
	"errors"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Lowering starts only from the completed analysis of exactly the requested
// program, with every required fact proven. Advisories never block it.
// Rules: rules/compiler/compiler_pipeline.md — §§ 26(1)-(2), 33(1)-(3).
func TestLoweringReadinessGate(t *testing.T) {
	parse := func(source string) *ast.Program {
		p := parser.New(lexer.New("module main\n" + source))
		result := p.Parse()
		if result.HasErrors {
			t.Fatal(p.Errors())
		}
		return result.Program
	}
	blocked := func(name string, analyzer *Analyzer, program *ast.Program, causes bool) *AnalysisIncompleteError {
		var incomplete *AnalysisIncompleteError
		if err := analyzer.ValidateLoweringReadiness(program, "main"); !errors.As(err, &incomplete) || (len(incomplete.Causes) != 0) != causes {
			t.Fatalf("%s: %v", name, err)
		}
		return incomplete
	}
	valid := parse("fn Main() int { return 1 }\n")
	analyzer := NewAnalyzer()
	missing := blocked("never analyzed", analyzer, valid, false).SemanticDiagnostics()
	if len(missing) != 1 || missing[0].ProofState != diagnostics.ProofUnproven || missing[0].ID != diagnostics.RequiredProofUnavailable {
		t.Fatal(missing)
	}
	if errs := analyzer.Analyze(valid); len(errs) != 0 {
		t.Fatal(errs)
	}
	if err := analyzer.ValidateLoweringReadiness(valid, "main"); err != nil {
		t.Fatal(err)
	}
	blocked("equal source, other snapshot", analyzer, parse("fn Main() int { return 1 }\n"), false)
	blocked("no program", analyzer, nil, false)
	blocked("no analyzer", nil, valid, false)

	// Reuse forgets the earlier snapshot, and cancellation completes nothing.
	invalid := parse("fn Main() int { return missing }\n")
	reported := analyzer.Analyze(invalid)
	incomplete := blocked("invalid", analyzer, invalid, true)
	if len(incomplete.SemanticDiagnostics()) != len(reported) {
		t.Fatal(incomplete.Causes)
	}
	incomplete.Causes[0].Message = "changed"
	if blocked("detached", analyzer, invalid, true).Causes[0].Message == "changed" {
		t.Fatal("gate shares its stored errors")
	}
	blocked("earlier snapshot", analyzer, valid, false)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	fresh := NewAnalyzer()
	if _, err := fresh.AnalyzeContext(cancelled, valid); err == nil {
		t.Fatal("cancellation ignored")
	}
	blocked("cancelled", fresh, valid, false)

	// Facts of one plan never open the gate for another.
	fresh.Analyze(valid)
	fresh.AssumeAllocationPolicy("noalloc")
	blocked("changed plan", fresh, valid, false)
	fresh.Analyze(valid)
	if err := fresh.ValidateLoweringReadiness(valid, "main"); err != nil {
		t.Fatal(err)
	}

	// An Unproven requirement blocks; a warning does not.
	unproven := parse("fn Store(to: ref mut Option[ref int], from: ref int) void {\n    *to = Some(from)\n}\n")
	analyzer = NewAnalyzer()
	analyzer.Analyze(unproven)
	if causes := blocked("unproven", analyzer, unproven, true).Causes; causes[0].ProofState != diagnostics.ProofUnproven {
		t.Fatal(causes)
	}
	advised := parameterRegressionProgram(t, "iterator_lowering_readiness_valid")
	analyzer = NewAnalyzerWithDepth(AnalysisInteractive)
	if errs := analyzer.Analyze(advised); len(errs) != 0 || len(analyzer.Warnings()) == 0 {
		t.Fatal("expected only advisories", errs, analyzer.Warnings())
	}
	if err := analyzer.ValidateLoweringReadiness(advised, "main"); err != nil {
		t.Fatal(err)
	}
}
