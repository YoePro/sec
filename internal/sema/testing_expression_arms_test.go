package sema

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestTestingExpressionArmValueTypes excludes invocation-ending arms from
// match result inference on both scalar widths and every analysis depth.
// A continuing void operation still cannot stand in for an int result.
// Rules: rules/control-flow/flowcontrol_match.md — §§ 20(2)–(3), 22;
// rules/tooling/testing.md — §§ 12–14, 33.2.
func TestTestingExpressionArmValueTypes(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/testing_expression_arms/expression_test.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint16{32, 64} {
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(fmt.Sprintf("%d/%s", width, depth), func(t *testing.T) {
				p := parser.New(lexer.NewWithFile(string(data), "expression_test.sec"))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithScalarPlanAndDepth(layout.ResolvedScalarPlan{PointerWidthBits: width}, depth)
				a.SetCompilationMode(CompilationTest)
				if errs := a.Analyze(program); len(errs) != 0 {
					t.Fatal(errs)
				}
			})
		}
	}
	_, errs, _ := analyzeTestBoundarySource(t, `module entries
type E enum error { Missing }
fn Pick() Result[int,E] { return Ok(1) }
test "continuing void is not a value" {
    let value := match Pick() {
        Ok(_) => testing.Log("continues")
        Err(_) => 1
    }
    discard value
}
`)
	found := false
	for _, err := range errs {
		if strings.Contains(err.Message, "match arms must produce compatible types") {
			found = true
		}
	}
	if !found {
		t.Fatalf("continuing void arm accepted as an int result: %v", errs)
	}
}
