package sema

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestExactLoopArenaCapacityWitnesses checks actual repeated success demand,
// Reset bridges and conservative boundaries on both widths and all depths.
// Rules: rules/memory/arena.md — §§84,89,114A(3)–(8).
func TestExactLoopArenaCapacityWitnesses(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/arena_capacity_loops.sec")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"Repeated": "24", "Inclusive": "24", "Nested": "1000000000000000000", "ResetBridge": "24", "BeforeLoop": "24", "AfterLoop": "24"}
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
					plan.BoundedMemory = layout.BoundedMemoryFacts{Policy: policy, Provenance: "variant.loop.allocation"}
					parsed := parser.New(lexer.NewWithFile(string(source), "arena_capacity_loops.sec")).Parse()
					if parsed.HasErrors {
						t.Fatal(parsed.Diagnostics)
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
						if diagnostic.ID != id || diagnostic.Severity != severity || diagnostic.ProofState != diagnostics.ProofInvalid ||
							!strings.Contains(diagnostic.Message, "variant.loop.allocation") || len(diagnostic.Related) == 0 || len(diagnostic.Related) > 2 || diagnostic.Help == "" {
							t.Fatalf("incomplete loop diagnostic: %+v", diagnostic)
						}
					}
					if count != len(want) {
						t.Fatalf("got %d proven excesses, want %d; errors=%v warnings=%v", count, len(want), errors, a.Warnings())
					}
					seen := 0
					for _, report := range a.ArenaDemandReports() {
						for _, summary := range report.Summaries {
							seen++
							bytes, proven := want[report.Name]
							if (summary.Exceedance != nil) != proven {
								t.Fatalf("%s: wrong proof presence: %+v", report.Name, summary)
							}
							if !proven {
								continue
							}
							proof := summary.Exceedance
							if proof.PayloadBytes.String() != bytes {
								t.Fatalf("%s: got %s want %s", report.Name, proof.PayloadBytes, bytes)
							}
							sites := map[lexer.Token]bool{}
							for _, site := range proof.AllocationSites {
								if sites[site] || site.Line == 0 || site.File == "" {
									t.Fatalf("duplicate or missing witness: %+v", proof)
								}
								sites[site] = true
							}
						}
					}
					if seen != 16 {
						t.Fatalf("missing loop cases: %d", seen)
					}
				})
			}
		}
	}
}
