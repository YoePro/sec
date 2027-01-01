package sema

import (
	"os"
	"testing"
)

// TestExecutionHandleConversions checks independent owning conversion answers
// and fresh repeated analysis, including joined-state preservation and failure
// exits. It uses the shared source-matrix contract, not conversion internals.
// Rules: rules/types/types.md §22.1(9)–(13); applied MD-166 correction §3(2–4).
func TestExecutionHandleConversions(t *testing.T) {
	checkSourceMatrix(t, "sema/named_execution_handles/conversions")
}

// TestExecutionHandleConversionPlans requires both the ordinary ownership plan
// and the nominal conversion plan, retaining the already-consumed join fact.
// Rules: applied MD-166 correction §3(2); types.md §22.1(10–12).
func TestExecutionHandleConversionPlans(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/named_execution_handles/conversions/joined_chain_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, failures := analyzeSourceWithAnalyzer(t, string(source))
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	count := 0
	for call, plan := range a.resolvedNamedConversions {
		if _, owning := executionHandleCarrier(plan.TargetType); !owning {
			continue
		}
		count++
		if !plan.handleLifecycle.Current || !plan.handleLifecycle.AtExit || plan.handleLifecycle.CurrentAt.Line == 0 {
			t.Fatalf("join fact lost: %+v", plan)
		}
		if moved, explicit := explicitMoveArgument(call.Arguments[0]); explicit {
			transfer, known := a.ResolvedTransferPlanOf(moved.Right)
			if !known || transfer.Action != TransferMove || transfer.OwnershipAfter != TransferMoved || transfer.Source.Root != "work" {
				t.Fatalf("missing canonical ownership transfer: %+v %v", transfer, known)
			}
		}
	}
	if count != 2 {
		t.Fatalf("expected inner and outer nominal transfer, got %d", count)
	}
}
