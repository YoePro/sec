package sema

import (
	"fmt"
	"os"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestCompoundWidening preserves operation-local widening and independently
// checks storage identity, on both scalar plans. Rules: rules/foundations/operators.md
// §§ 17(7)-(11), 84-87; MD-156 § 3(5).
func TestCompoundWidening(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		for _, valid := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d/%t", width, valid), func(t *testing.T) {
				name := "valid"
				if !valid {
					name = "invalid"
				}
				source, err := os.ReadFile("../../testdata/sema/compound_widening/" + name + ".sec")
				if err != nil {
					t.Fatal(err)
				}
				parsed := parser.New(lexer.NewWithFile(string(source), name+".sec")).Parse()
				if parsed.HasErrors {
					t.Fatal(parsed.Diagnostics)
				}
				a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
				errors := a.Analyze(parsed.Program)
				if !valid {
					if len(errors) != 6 {
						t.Fatalf("want six isolated operand/storage errors, got %v", errors)
					}
					return
				}
				if len(errors) != 0 {
					t.Fatal(errors)
				}
				if len(a.resolvedCompoundAssignments) != 24 {
					t.Fatalf("want 24 common-type facts, got %d", len(a.resolvedCompoundAssignments))
				}
				for stmt := range a.resolvedCompoundAssignments {
					fact, ok := a.ResolvedCompoundAssignmentOf(stmt)
					if !ok || fact.OperandType == nil || !sameConcreteType(fact.ResultType, *fact.OperandType) || !sameConcreteType(fact.LeftType, fact.ResultType) {
						t.Fatalf("missing operand/store facts: %+v", fact)
					}
					expected := fact.OperandType.Name
					fact.OperandType.Name = "changed"
					if fact.Decimal != nil {
						fact.Decimal.PossibleFailures[0] = "changed"
					}
					again, _ := a.ResolvedCompoundAssignmentOf(stmt)
					if again.OperandType.Name != expected || again.Decimal != nil && again.Decimal.PossibleFailures[0] == "changed" {
						t.Fatal("compound fact query aliases compiler state")
					}
				}
			})
		}
	}
}
