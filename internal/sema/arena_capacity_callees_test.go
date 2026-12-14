package sema

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestClosedHelperArenaCapacityWitnesses checks resolved-domain composition,
// forwarding, loop calls, callee Reset windows, recursion and local handling.
// Declaration order, target width and analysis depth cannot alter the proof.
// Rules: rules/memory/arena.md — §§68,84–87,89,114A(3)–(8);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§76,79–81.
func TestClosedHelperArenaCapacityWitnesses(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/arena_capacity_callees.sec")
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
					plan.BoundedMemory = layout.BoundedMemoryFacts{Policy: policy, Provenance: "variant.helpers.allocation"}
					parsed := parser.New(lexer.NewWithFile(string(source), "arena_capacity_callees.sec")).Parse()
					if parsed.HasErrors {
						t.Fatal(parsed.Diagnostics)
					}
					if depth == AnalysisStandard {
						for left, right := 1, len(parsed.Program.Statements)-1; left < right; left, right = left+1, right-1 {
							parsed.Program.Statements[left], parsed.Program.Statements[right] = parsed.Program.Statements[right], parsed.Program.Statements[left]
						}
					}
					a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
					errors := a.Analyze(parsed.Program)
					if policy == layout.BoundedMemoryPermissive && len(errors) != 0 {
						t.Fatal(errors)
					}
					count := 0
					for _, diagnostic := range append(errors, a.Warnings()...) {
						if diagnostic.ID != diagnostics.ArenaCapacityExceeded && diagnostic.ID != diagnostics.ArenaCapacityExceededAdvisory {
							continue
						}
						count++
						id, severity := diagnostics.ArenaCapacityExceededAdvisory, diagnostics.SeverityWarning
						if policy == layout.BoundedMemoryStrict {
							id, severity = diagnostics.ArenaCapacityExceeded, diagnostics.SeverityError
						}
						if diagnostic.ID != id || diagnostic.Severity != severity || diagnostic.ProofState != diagnostics.ProofInvalid || !strings.Contains(diagnostic.Message, "24 bytes") || !strings.Contains(diagnostic.Message, "variant.helpers.allocation") || len(diagnostic.Related) != 1 {
							t.Fatalf("incomplete helper proof: %+v", diagnostic)
						}
					}
					if count != 5 {
						t.Fatalf("got %d excesses, want 5; errors=%v warnings=%v", count, errors, a.Warnings())
					}
					identities := fmt.Sprintf("%#v", a.placeIdentities)
					seen := 0
					for _, report := range a.ArenaDemandReports() {
						for _, summary := range report.Summaries {
							seen++
							want := report.Name == "Calls" || report.Name == "ExplicitBorrow" || report.Name == "LoopCalls" || report.Name == "BridgeCalls" || report.Name == "StaticCalls"
							if (summary.Exceedance != nil) != want {
								t.Fatalf("%s: wrong proof presence %+v", report.Name, summary)
							}
							if !want {
								continue
							}
							if summary.Exceedance.PayloadBytes.String() != "24" || len(summary.Exceedance.AllocationSites) != 1 || summary.Exceedance.AllocationSites[0].Line != 4 {
								t.Fatal(summary.Exceedance)
							}
							summary.Exceedance.PayloadBytes.SetInt64(0)
							summary.Exceedance.AllocationSites[0].Line = 999
						}
					}
					if seen != 13 {
						t.Fatalf("missing domains: %d", seen)
					}
					for _, statement := range parsed.Program.Statements {
						fn, ok := statement.(*ast.FunctionDeclaration)
						if !ok || fn.Name.Value != "Calls" {
							continue
						}
						// Missing bodies revoke the exact proof; cached results
						// are query-local and cannot survive evidence removal.
						bodies := a.arenaDemandBodies
						a.arenaDemandBodies = nil
						if summary := a.ArenaDemandSummariesOf(fn.Body)[0]; summary.Exceedance != nil {
							t.Fatal("unavailable callee retained a proof")
						}
						a.arenaDemandBodies = bodies
						// Open/foreign and generic targets cannot borrow the
						// closed declaration's cached payload proof.
						attempt := fn.Body.Statements[2].(*ast.ExpressionStatement).Expression.(*ast.TryExpression)
						call := attempt.Expression.(*ast.CallExpression)
						original := a.resolvedCalls[call]
						candidates := []ResolvedCall{original, original, original, original}
						candidates[0].Kind = ResolvedForeignCall
						candidates[1].Kind = ResolvedInterfaceMethodCall
						candidates[2].Function.GenericParameters = []string{"T"}
						candidates[3].Function.InstantiationIdentity = "unavailable-specialization"
						for _, candidate := range candidates {
							a.resolvedCalls[call] = candidate
							if summary := a.ArenaDemandSummariesOf(fn.Body)[0]; summary.Exceedance != nil {
								t.Fatal("open or generic target retained proof")
							}
						}
						a.resolvedCalls[call] = original
						summary := a.ArenaDemandSummariesOf(fn.Body)[0]
						if summary.Exceedance == nil || summary.Exceedance.PayloadBytes.String() != "24" || summary.Exceedance.AllocationSites[0].Line != 4 {
							t.Fatal("query aliases or mutates evidence", summary)
						}
					}
					if identities != fmt.Sprintf("%#v", a.placeIdentities) {
						t.Fatal("query allocated semantic identities")
					}
				})
			}
		}
	}
}
