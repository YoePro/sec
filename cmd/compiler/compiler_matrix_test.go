package main

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// TestCompilerMatrixSelectionConformance connects the shared inspectable plan,
// real parser/Sema observations and obligation evidence on LP64, LLP64 and
// 32-bit plans. Independent numeric/diagnostic expectations must detect a
// deliberately substituted host-width plan; no cross-target code is executed.
// Rules: rules/compiler/compiler_testing.md §§19,44–46,48–54;
// rules/platform/abi.md §19; rules/platform/ffi.md §§5,8.
func TestCompilerMatrixSelectionConformance(t *testing.T) {
	plans := map[string]layout.ResolvedScalarPlan{}
	matrixPlans := []testsupport.MatrixPlan{}
	for _, targetCase := range []struct {
		name          string
		pointer, long uint16
	}{{"linux-amd64", 64, 64}, {"windows-amd64", 64, 32}, {"linux-arm64", 64, 64}, {"linux-armv7", 32, 32}} {
		target, ok := parseCompilerTarget(targetCase.name)
		if !ok {
			t.Fatal(targetCase.name)
		}
		definition, ok := findTargetDefinition(target)
		if !ok {
			t.Fatal(targetCase.name)
		}
		plan, err := definition.scalarPlan()
		if err != nil || plan.PointerWidthBits != targetCase.pointer || plan.CABI.LongBits != targetCase.long {
			t.Fatalf("target disagrees with independent width oracle: %s, %+v, %v", targetCase.name, plan, err)
		}
		plans[targetCase.name] = plan
		matrixPlans = append(matrixPlans, testsupport.MatrixPlan{ID: targetCase.name, Target: targetCase.name, Variant: "semantic-check", ABI: plan.CABI.Name, Facts: map[string]string{"pointer-width": fmt.Sprint(plan.PointerWidthBits)}})
	}
	suite := testsupport.CompilerSuite{Schema: testsupport.CompilerSuiteSchema}
	for _, c := range []struct {
		id, requirement string
		plans           []string
		facts           []testsupport.CompilerFact
	}{
		{"fits-long64", "c-long64", []string{"linux-amd64", "linux-arm64"}, []testsupport.CompilerFact{}},
		{"overflows-long32", "c-long32", []string{"windows-amd64", "linux-armv7"}, []testsupport.CompilerFact{{Kind: "value", Value: "value 3000000000 overflows c::long"}, {Kind: "value", Value: "line=4"}}},
	} {
		suite.Cases = append(suite.Cases, testsupport.CompilerTestCase{ID: c.id, Fixture: "wide.sec", Contract: "rules/platform/abi.md §19", Expect: testsupport.CompilerExpectation{Mode: testsupport.FactsExactly, Required: c.facts}, Matrix: testsupport.MatrixSpec{Plans: matrixPlans, Requirements: []testsupport.MatrixRequirement{{ID: c.requirement, Intent: "execute", Plans: c.plans, Dimensions: map[string][]string{"implementation-path": {"parser/sema"}}}}}})
	}
	preview, err := testsupport.PlanCompilerSelection(suite, nil)
	if err != nil {
		t.Fatal(err)
	}
	obligations := []testsupport.CompilerObligation{{ID: "c-long-boundaries", Owner: "frontend.ffi-v2", Rule: "rules/platform/abi.md §19", Bindings: []testsupport.CompilerEvidenceBinding{{CaseID: "fits-long64", RequirementID: "c-long64"}, {CaseID: "overflows-long32", RequirementID: "c-long32"}}}}
	for _, substitutePlan := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		calls := 0
		results, err := testsupport.RunCompilerSuite(ctx, os.DirFS("../../testdata/compiler_testing/plan_isolation/abi"), suite, nil, func(_ context.Context, invocation testsupport.CompilerInvocation) (testsupport.CompilerObservation, error) {
			calls++
			plan := plans[invocation.Cell.PlanID]
			if substitutePlan {
				plan = plans["linux-amd64"]
			}
			p := parser.New(lexer.NewWithFile(string(invocation.Source), "wide.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) > 0 {
				return testsupport.CompilerObservation{}, fmt.Errorf("parser: %v", p.Errors())
			}
			a := sema.NewAnalyzerWithScalarPlan(plan)
			facts := []testsupport.CompilerFact{}
			for _, diagnostic := range a.Analyze(program) {
				facts = append(facts, testsupport.CompilerFact{Kind: "value", Value: diagnostic.Message}, testsupport.CompilerFact{Kind: "value", Value: fmt.Sprintf("line=%d", diagnostic.Line)})
			}
			return testsupport.CompilerObservation{Completed: true, Facts: facts}, nil
		})
		cancel()
		if err != nil || calls != 4 || len(results) != 8 {
			t.Fatal(calls, len(results), err)
		}
		histories := []testsupport.CompilerCellHistory{}
		for i, result := range results {
			if !reflect.DeepEqual(result.Cell, preview.Cases[i/4].Cells[i%4]) {
				t.Fatal("inspected and executed plans differ")
			}
			if result.Cell.State == "ready" {
				histories = append(histories, testsupport.CompilerCellHistory{CellID: result.Cell.ID, Attempts: []testsupport.CompilerCaseResult{result}})
			} else if result.State != "not-applicable" || result.Completed {
				t.Fatal("excluded plan became evidence", result)
			}
		}
		graph, err := testsupport.AuditCompilerEvidence(suite, obligations, histories)
		if err != nil || len(graph) != 1 || graph[0].Satisfied == substitutePlan {
			t.Fatal("wrong-plan substitution escaped the independent oracle", graph, err)
		}
		if !substitutePlan {
			graph, err = testsupport.AuditCompilerEvidence(suite, obligations, histories[:len(histories)-1])
			if err != nil || graph[0].Satisfied {
				t.Fatal("missing required target inherited another target's pass", graph, err)
			}
		}
	}
}
