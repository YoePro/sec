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

// TestProvenArenaCapacityExceedance separates actual payload proofs from
// padding upper bounds, conditional paths, handled failure, unknown counts,
// unknown providers and callee Reset effects, at every analysis depth.
// Rules: rules/memory/arena.md — §§89,114A(3)–(5),(8).
func TestProvenArenaCapacityExceedance(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/arena_capacity_exceedance.sec")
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
				for _, disabled := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%s/%s/off=%v", arch, depth, policy, disabled), func(t *testing.T) {
						plan := base
						plan.Allocation = layout.AssumedAllocation("hosted") // armv7 has no qualified heap
						plan.BoundedMemory = layout.BoundedMemoryFacts{Policy: policy, Provenance: "variant.test.allocation"}
						parsed := parser.New(lexer.NewWithFile(string(source), "arena_capacity_exceedance.sec")).Parse()
						if parsed.HasErrors {
							t.Fatal(parsed.Diagnostics)
						}
						a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
						if disabled {
							a.SetDiagnosticRules(diagnostics.RulePolicy{diagnostics.ArenaCapacityExceeded: "off", diagnostics.ArenaCapacityExceededAdvisory: "off"})
						}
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
							wantID, wantSeverity := diagnostics.ArenaCapacityExceededAdvisory, diagnostics.SeverityWarning
							if policy == layout.BoundedMemoryStrict {
								wantID, wantSeverity = diagnostics.ArenaCapacityExceeded, diagnostics.SeverityError
							}
							if diagnostic.ID != wantID || diagnostic.Severity != wantSeverity || diagnostic.ProofState != diagnostics.ProofInvalid ||
								!strings.Contains(diagnostic.Message, "24 bytes") || !strings.Contains(diagnostic.Message, "16-byte backing") ||
								!strings.Contains(diagnostic.Message, "variant.test.allocation") || len(diagnostic.Related) != 2 || diagnostic.Help == "" {
								t.Fatalf("incomplete proof diagnostic: %+v", diagnostic)
							}
						}
						want := 2
						if disabled && policy == layout.BoundedMemoryPermissive {
							want = 0
						}
						if count != want {
							t.Fatalf("got %d exceedance diagnostics, want %d; errors=%v warnings=%v", count, want, errors, a.Warnings())
						}
						identities := fmt.Sprintf("%#v", a.placeIdentities)
						seen := map[string]bool{}
						for _, report := range a.ArenaDemandReports() {
							for _, summary := range report.Summaries {
								proved := report.Name == "Exceeded" || report.Name == "PrefixExceeded"
								if (summary.Exceedance != nil) != proved {
									t.Fatal("upper bound became a proof or known prefix lost its proof", report.Name, summary)
								}
								seen[report.Name] = true
								if proved {
									summary.Exceedance.PayloadBytes.SetInt64(0)
									summary.Exceedance.AllocationSites[0].Line = 9999
								}
							}
						}
						if len(seen) != 10 {
							t.Fatal("missing counterexample coverage", seen)
						}
						for _, report := range a.ArenaDemandReports() {
							for _, summary := range report.Summaries {
								if proof := summary.Exceedance; proof != nil && (proof.PayloadBytes.String() != "24" || proof.AllocationSites[0].Line == 9999) {
									t.Fatal("proof query aliases stored evidence")
								}
							}
						}
						if identities != fmt.Sprintf("%#v", a.placeIdentities) {
							t.Fatal("proof query allocated identities")
						}
					})
				}
			}
		}
	}
}
