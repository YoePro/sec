package semantic

import (
	"os"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// TestFloatSwitchSourceMatrix preserves selected scalar identities and ordered
// equality/range/relational semantics in the source-ordered switch CFG.
// Rules: rules/control-flow/flowcontrol_switch.md — §§4–10,16,39;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§20–27,63–69.
func TestFloatSwitchSourceMatrix(t *testing.T) {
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
		m, err := Build(program, a, BuildOptions{RequestedModule: "main", SourceFiles: []string{"switch_float.sec"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(m); err != nil {
			t.Fatal(err)
		}
		for _, fn := range m.Functions {
			if fn.Name != "Classify" && fn.Name != "Narrow" && fn.Name != "Target" {
				continue
			}
			count, subjectCalls := 0, 0
			predicates := map[IntegerComparePredicate]bool{}
			for _, block := range fn.Blocks {
				for _, op := range block.Operations {
					if op.Kind == OpDirectCall {
						subjectCalls++
					}
					if op.Kind == OpIntCompare {
						t.Fatal("float switch used integer comparison", fn.Name)
					}
					if op.Kind != OpFloatCompare {
						continue
					}
					count++
					predicates[op.IntegerCompare] = true
					want := uint16(64)
					if fn.Name == "Narrow" {
						want = 32
					}
					if fn.Name == "Target" {
						want = width
					}
					if op.FloatSemantics.FormatBits != want || op.FloatSemantics.ComparisonPredicate != "o"+string(op.IntegerCompare) || op.FloatSemantics.FastMath != "none" {
						t.Fatal(fn.Name, op.FloatSemantics)
					}
				}
			}
			if count == 0 || fn.Name == "Classify" && subjectCalls != 1 {
				t.Fatal(fn.Name, count, subjectCalls)
			}
			if fn.Name == "Classify" {
				for _, predicate := range []IntegerComparePredicate{IntegerCompareEQ, IntegerCompareLT, IntegerCompareLE, IntegerCompareGE} {
					if !predicates[predicate] {
						t.Fatal("missing case family", predicate)
					}
				}
			}
		}
	}
}
