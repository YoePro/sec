package semantic

import (
	"errors"
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// A finite demand graph may exceed a compiler budget. It must remain distinct
// from semantic non-convergence and unsupported lowering, and a larger budget
// must compile the same graph without changing the successful module's identity.
// Rules: rules/compiler/monomorphization.md — §§18.7–18.8,20.3,23.12.
func TestSpecializationResourceBudget(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/generics/closure_boundary/budget.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "budget.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := sema.NewAnalyzer()
	if errs := a.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	low, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 17, SpecializationLimit: 1})
	var limit *SpecializationLimitError
	var unsupported *UnsupportedFeatureError
	if low != nil || !errors.As(err, &limit) || errors.As(err, &unsupported) {
		t.Fatalf("wrong budget failure: %v, %v", low, err)
	}
	if limit.Limit != 1 || limit.Requested != 2 || limit.Template != "Identity" || limit.Location.Line != 4 {
		t.Fatal(limit)
	}
	facts := limit.SemanticDiagnostics()
	if len(facts) != 1 || facts[0].ID != diagnostics.SpecializationResourceLimit || facts[0].ProofState != "" || facts[0].Arguments["diagnostic_class"] != "resource-limit" {
		t.Fatal(facts)
	}
	facts[0].Arguments["limit"] = "corrupt"
	if limit.SemanticDiagnostics()[0].Arguments["limit"] != "1" {
		t.Fatal("mutable budget diagnostic")
	}
	var baseline string
	for _, budget := range []int{2, 3, 0} {
		module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 17, SpecializationLimit: budget})
		if err != nil {
			t.Fatal(budget, err)
		}
		if len(specializationIDs(module)) != 2 {
			t.Fatal("duplicate requests counted as new demands")
		}
		if baseline == "" {
			baseline = Format(module)
		} else if Format(module) != baseline {
			t.Fatal("compiler budget changed semantic identity")
		}
	}
	if module, err := Build(program, a, BuildOptions{SpecializationLimit: -1}); module != nil || err == nil || !strings.Contains(err.Error(), "budget cannot be negative") {
		t.Fatal(module, err)
	}
}
