package secmlir

import (
	"os"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// TestEmitFloatSwitch keeps strict ordered float predicates through emission
// on both scalar plans; switch control flow stays explicit and source ordered.
// Rules: rules/control-flow/flowcontrol_switch.md — §§4–10,39;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§24–27,64–69.
func TestEmitFloatSwitch(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/control_flow/switch_float/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint16{32, 64} {
		p := parser.New(lexer.NewWithFile(string(data), "switch_float.sec"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := sema.NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
		if errors := a.Analyze(program); len(errors) != 0 {
			t.Fatal(errors)
		}
		m, err := semantic.Build(program, a, semantic.BuildOptions{RequestedModule: "main"})
		if err != nil {
			t.Fatal(err)
		}
		out, err := Emit(m, testPlan(width))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`sec.comparison_predicate = "oeq"`, `sec.comparison_predicate = "olt"`, `sec.comparison_predicate = "ole"`, `sec.comparison_predicate = "oge"`, `sec.fast_math = "none"`} {
			if !strings.Contains(string(out), want) {
				t.Fatal("missing float switch policy", want, string(out))
			}
		}
	}
}
