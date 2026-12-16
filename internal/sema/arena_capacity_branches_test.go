package sema

import (
	"fmt"
	"os"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestConditionalArenaCapacityWitnesses checks branch lower bounds and their
// exclusions on both target widths, all analysis depths and both policies.
// This proof diagnoses excess; it never certifies that backing fits demand.
// Rules: rules/memory/arena.md — §§83–84,89,114A(2)–(8).
func TestConditionalArenaCapacityWitnesses(t *testing.T) {
	want := map[string]bool{"BothBranches": true, "AfterJoin": true, "MixedReset": true, "BranchLoop": true, "BothReset": true, "Nested": true, "ElseIf": true, "ClosedHelper": true, "BooleanCondition": true, "PeaksInBranches": true}
	testConditionalArenaCapacityWitnesses(t, "arena_capacity_branches.sec", want, 17)
}

// TestConditionCallArenaCapacityWitnesses checks resolved predicate effects,
// return-expression effects and lazy execution without promoting unknown callees.
// Rules: rules/foundations/operators.md — §13; arena.md — §§83–87,114A(3).
func TestConditionCallArenaCapacityWitnesses(t *testing.T) {
	want := map[string]bool{"ConditionAllocation": true, "ConditionBeforeReset": true, "ConditionCallFirst": true, "FalseSelection": true, "NegatedCall": true, "EagerEquality": true, "EagerResetFirst": true, "AlwaysRightAnd": true, "AlwaysRightOr": true, "SkipRightResetOr": true, "SkipRightResetAnd": true, "UnknownLeftForcedTrue": true, "UnknownLeftForcedFalse": true, "TerminalAllocation": true, "TerminalReset": true, "TerminalSkipReset": true, "TerminalSkipAllocation": true, "TerminalCached": true, "TerminalSkipRecursion": true}
	testConditionalArenaCapacityWitnesses(t, "arena_capacity_conditions.sec", want, 30)
}

// TestResultReturnArenaCapacityWitnesses checks complete Result and return-try
// forwarding in bool/void helpers without accepting recursive/handled effects.
// Rules: rules/errors/errorhandling.md — §§5,26; arena.md — §§82–87,114A(3).
func TestResultReturnArenaCapacityWitnesses(t *testing.T) {
	want := map[string]bool{"DirectBool": true, "TryBool": true, "DirectVoid": true, "TryVoid": true, "NestedBool": true, "BeforeReturnReset": true, "ForwardedFalse": true, "ForwardedTryFalse": true}
	testConditionalArenaCapacityWitnesses(t, "arena_capacity_return_forwarding.sec", want, 12)
}

// TestBoundConditionArenaCapacityWitnesses preserves bool-local initializer
// effects through later reads, helper returns and loops without guessing truth.
// Rules: rules/foundations/operators.md — §11.1; arena.md — §§82–87,114A(3).
func TestBoundConditionArenaCapacityWitnesses(t *testing.T) {
	want := map[string]bool{"BoundConditionAllocation": true, "BoundHelperReturn": true, "BoundHelperCall": true, "BoundLoop": true, "BoundBranchBoth": true}
	testConditionalArenaCapacityWitnesses(t, "arena_capacity_bound_conditions.sec", want, 9)
}

// TestHelperReturnArenaCapacityWitnesses separates early helper returns from
// continuing branches, preserving Reset and bool-result uncertainty.
// Rules: rules/control-flow/flowcontrol_if.md — §§2–4,18–19; arena.md — §§82–87,114A(3).
func TestHelperReturnArenaCapacityWitnesses(t *testing.T) {
	want := map[string]bool{"EarlyBoth": true, "EarlyFallthrough": true, "EarlyCommonPrefix": true, "EarlyBoolBoth": true, "EarlyBoolDifferent": true, "EarlyVoidImplicit": true, "EarlyKnownSkip": true, "EarlyBoolAgree": true}
	testConditionalArenaCapacityWitnesses(t, "arena_capacity_helper_returns.sec", want, 13)
}

// testConditionalArenaCapacityWitnesses shares the policy/depth/width matrix
// for independently proven excess and its source/diagnostic counterexamples.
// Rules: rules/memory/arena.md — §§83–87,114A(2)–(8).
func testConditionalArenaCapacityWitnesses(t *testing.T, fixture string, want map[string]bool, caseCount int) {
	t.Helper()
	source, err := os.ReadFile("../../testdata/sema/" + fixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		base, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			for _, policy := range []layout.BoundedMemoryPolicy{layout.BoundedMemoryPermissive, layout.BoundedMemoryStrict} {
				t.Run(fmt.Sprintf("%s/%s/%s", arch, depth, policy), func(t *testing.T) {
					plan := base
					plan.BoundedMemory = layout.BoundedMemoryFacts{Policy: policy, Provenance: "variant.branch.allocation"}
					parsed := parser.New(lexer.NewWithFile(string(source), fixture)).Parse()
					if parsed.HasErrors {
						t.Fatal(parsed.Diagnostics)
					}
					a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
					errors := a.Analyze(parsed.Program)
					if policy == layout.BoundedMemoryPermissive && len(errors) != 0 {
						t.Fatal(errors)
					}
					diagnosticsSeen := 0
					for _, diagnostic := range append(errors, a.Warnings()...) {
						if diagnostic.ID != diagnostics.ArenaCapacityExceeded && diagnostic.ID != diagnostics.ArenaCapacityExceededAdvisory {
							continue
						}
						diagnosticsSeen++
						id, severity := diagnostics.ArenaCapacityExceededAdvisory, diagnostics.SeverityWarning
						if policy == layout.BoundedMemoryStrict {
							id, severity = diagnostics.ArenaCapacityExceeded, diagnostics.SeverityError
						}
						if diagnostic.ID != id || diagnostic.Severity != severity || diagnostic.ProofState != diagnostics.ProofInvalid || diagnostic.Help == "" || len(diagnostic.Related) == 0 {
							t.Fatalf("incomplete diagnostic: %+v", diagnostic)
						}
					}
					seen := map[string]bool{}
					for _, report := range a.ArenaDemandReports() {
						for _, summary := range report.Summaries {
							if summary.CapacityBytes == nil {
								continue
							}
							seen[report.Name] = true
							proof := summary.Exceedance
							if (proof != nil) != want[report.Name] {
								t.Fatalf("%s: wrong proof presence: %+v", report.Name, summary)
							}
							if report.Name == "BothBranches" && (summary.Bytes == nil || summary.Bytes.String() != "24") {
								t.Fatal("ordinary branch maximum changed", summary)
							}
							if report.Name == "OptionalBranch" && !summary.UpperBoundExceedsBacking() {
								t.Fatal("optional branch lost upper-bound evidence", summary)
							}
							if proof != nil {
								if proof.PayloadBytes.String() != "20" {
									t.Fatalf("%s: got %s want 20", report.Name, proof.PayloadBytes)
								}
								unique := map[lexer.Token]bool{}
								for _, site := range proof.AllocationSites {
									if unique[site] || site.Line == 0 || site.File == "" {
										t.Fatal("bad branch sites", proof)
									}
									unique[site] = true
								}
								if len(unique) < 2 {
									t.Fatal("missing branch contributors", report.Name, proof)
								}
							}
						}
					}
					if diagnosticsSeen != len(want) || len(seen) != caseCount {
						t.Fatalf("incomplete matrix: %d diagnostics, %v summaries", diagnosticsSeen, seen)
					}
				})
			}
		}
	}
}
