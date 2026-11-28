package secmlir

import (
	"os"
	"sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"strings"
	"testing"
)

// A concretely closed generic graph without target layout may be retained and
// verified, but physical emission still requires its own resolved target plan.
// Rules: rules/compiler/monomorphization.md — §§13.2–13.4;
// rules/compiler/generics_lowering.md — §4.
func TestGenericClosureAndPhysicalPlanAreSeparate(t *testing.T) {
	for _, file := range []string{"layout_independent.sec", "budget.sec"} {
		source, err := os.ReadFile("../../../testdata/generics/closure_boundary/" + file)
		if err != nil {
			t.Fatal(err)
		}
		parsed := parser.New(lexer.NewWithFile(string(source), file)).Parse()
		if parsed.HasErrors {
			t.Fatal(parsed.Diagnostics)
		}
		a := sema.NewAnalyzer()
		if errs := a.Analyze(parsed.Program); len(errs) != 0 {
			t.Fatal(errs)
		}
		module, err := semantic.Build(parsed.Program, a, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 17})
		if err != nil {
			t.Fatal(err)
		}
		if err := semantic.VerifyTypeConcreteness(module.Types); err != nil {
			t.Fatal(err)
		}
		if output, err := EmitWithOptions(module, layout.ResolvedScalarPlan{}, EmitOptions{DialectVersion: 13}); err == nil || len(output) != 0 {
			t.Fatal("closure fabricated a physical target plan", err)
		}
		for _, width := range []uint16{32, 64} {
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 13})
			if file == "layout_independent.sec" {
				// Concrete raw pointers remain a distinct existing representation
				// boundary; a fully resolved type is not a lowering certificate.
				if err == nil || len(output) != 0 || !strings.Contains(err.Error(), "raw-pointer") {
					t.Fatal("lost separate raw-pointer representation boundary", err)
				}
			} else if err != nil || len(output) == 0 {
				t.Fatal(width, err)
			}
		}
	}
}
