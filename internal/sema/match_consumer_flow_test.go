package sema

import (
	"os"
	"testing"
)

// TestMatchCleanupConsumesCanonicalArmFlow checks that the registration's
// cleanup exit, branch continuation and published plan share one recorded fact.
// Returning payload owners have no artificial fallthrough cleanup edge.
// Rules: rules/control-flow/flowcontrol_match.md — §§18–24;
// rules/memory/destruction.md — §§6.1–6.2.
func TestMatchCleanupConsumesCanonicalArmFlow(t *testing.T) {
	source, err := os.ReadFile("../../testdata/control_flow/match_consumers/cleanup.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	scoped := 0
	for expression, plan := range a.resolvedMatchPlans {
		for _, resolved := range plan.Arms {
			arm := expression.Arms[resolved.SourceIndex]
			flow := a.matchArmFlows[arm]
			if flow != resolved.Flow || a.matchArmContinues(arm) != flow.CanContinue() {
				t.Fatal("cleanup and plan disagree")
			}
			if arm.BlockBody != nil {
				statements := arm.BlockBody.Statements
				arm.BlockBody.Statements = nil
				if a.matchArmContinues(arm) != flow.CanContinue() {
					t.Fatal("cleanup reconstructed body instead of consuming flow")
				}
				arm.BlockBody.Statements = statements
			}
			scope, owned := a.matchArmScopes[arm]
			if !owned {
				continue
			}
			scoped++
			id := a.cleanupScopes[scope]
			falling := false
			for _, exit := range a.cleanupFlow.exits {
				falling = falling || exit.Scope == id && exit.Kind == CleanupExitFallthrough
			}
			if falling != flow.CanContinue() {
				t.Fatalf("arm at %d: flow=%s fallthrough=%v", arm.Token.Line, flow, falling)
			}
		}
	}
	if scoped != 2 {
		t.Fatalf("owned arms=%d, want 2", scoped)
	}
}

// TestMatchTerminalExpressionFlow ensures direct terminal calls are recorded
// as exits for all consumers, rather than a continuing void expression arm.
// Rules: rules/control-flow/flowcontrol_match.md — §23;
// rules/tooling/testing.md — §12.2.
func TestMatchTerminalExpressionFlow(t *testing.T) {
	source, err := os.ReadFile("../../testdata/control_flow/match_consumers/terminal_test.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors, _ := analyzeTestBoundarySource(t, string(source))
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	if len(a.resolvedMatchPlans) != 1 {
		t.Fatal("missing match plan")
	}
	for expression, plan := range a.resolvedMatchPlans {
		if plan.CanContinue() {
			t.Fatal("terminal expression match acquired a continuation")
		}
		for _, resolved := range plan.Arms {
			arm := expression.Arms[resolved.SourceIndex]
			if resolved.Flow != MatchArmReturns || a.matchArmContinues(arm) {
				t.Fatalf("terminal arm flow=%s", resolved.Flow)
			}
		}
	}
}
