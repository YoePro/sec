package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// MD-152 §5: mandatory proof diagnostics are independent of analysis depth.
// Permissive unknown demand is deep information and unbounded demand warns
// only with limited backing. A conservative upper bound is not a violation.
func TestArenaDemandPolicy(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []string{"arena_demand_policy.sec", "arena_demand_report.sec"} {
		source, err := os.ReadFile("../../testdata/sema/" + fixture)
		if err != nil {
			t.Fatal(err)
		}
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			for _, policy := range []layout.BoundedMemoryPolicy{layout.BoundedMemoryPermissive, layout.BoundedMemoryStrict} {
				t.Run(fixture+"/"+string(depth)+"/"+string(policy), func(t *testing.T) {
					parsed := parser.New(lexer.NewWithFile(string(source), fixture)).Parse()
					if parsed.HasErrors {
						t.Fatal(parsed.Diagnostics)
					}
					plan.BoundedMemory = layout.BoundedMemoryFacts{Policy: policy, Provenance: "variant.test.allocation"}
					analyzer := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
					errors := analyzer.Analyze(parsed.Program)
					if policy == layout.BoundedMemoryStrict {
						want := []string{"in Open", "in Limited", "in Runtime ", "in RuntimeRecursive"}
						if fixture == "arena_demand_report.sec" {
							want = []string{"proven capacity exceedance"}
						}
						if len(errors) != len(want) {
							t.Fatalf("want %v, got %v", want, errors)
						}
						wantID, wantProof := diagnostics.ArenaDemandProofUnavailable, diagnostics.ProofUnproven
						if fixture == "arena_demand_report.sec" {
							wantID, wantProof = diagnostics.ArenaCapacityExceeded, diagnostics.ProofInvalid
						}
						for i, diagnostic := range errors {
							if diagnostic.ID != wantID || diagnostic.ProofState != wantProof ||
								!strings.Contains(diagnostic.Message, want[i]) || !strings.Contains(diagnostic.Message, "variant.test.allocation") || diagnostic.Line == 0 {
								t.Fatalf("unexpected strict diagnostic: %+v", diagnostic)
							}
						}
						return
					}
					if len(errors) != 0 {
						t.Fatal(errors)
					}
					var information, warnings int
					for _, diagnostic := range analyzer.Warnings() {
						switch diagnostic.ID {
						case diagnostics.ArenaDemandUnknown:
							if diagnostic.Severity != diagnostics.SeverityInformation || !strings.Contains(diagnostic.Message, "in Open") {
								t.Fatal(diagnostic)
							}
							information++
						case diagnostics.ArenaCapacityExceededAdvisory:
							if fixture != "arena_demand_report.sec" || diagnostic.ProofState != diagnostics.ProofInvalid || diagnostic.Severity != diagnostics.SeverityWarning {
								t.Fatal(diagnostic)
							}
							warnings++
						case diagnostics.ArenaDemandUnbounded:
							if diagnostic.Severity != diagnostics.SeverityWarning || !strings.Contains(diagnostic.Message, "in Limited") {
								t.Fatal(diagnostic)
							}
							warnings++
						}
					}
					wantInformation, wantWarnings := 0, 0
					if fixture == "arena_demand_report.sec" {
						wantWarnings = 1
					}
					if fixture == "arena_demand_policy.sec" {
						wantWarnings = 1
						if depth == AnalysisDeep {
							wantInformation = 1
						}
					}
					if information != wantInformation || warnings != wantWarnings {
						t.Fatalf("info = %d, warnings = %d, all = %v", information, warnings, analyzer.Warnings())
					}
				})
			}
		}
	}
}

// Under strict the domain record of a borrowed backing is part of its demand:
// one int needs at most 15 bytes and the record at most 15 more, so 30 bytes
// are proven and 29 are not. An Arena without demand needs no room.
// Rules: rules/memory/arena.md — §114A(2)–(4), (10); rules/memory/layout.md — §21(8).
func TestArenaDemandCountsDomainRecord(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	plan.BoundedMemory = layout.BoundedMemoryFacts{Policy: layout.BoundedMemoryStrict, Provenance: "variant.test.allocation"}
	source, err := os.ReadFile("../../testdata/sema/arena_demand_domain_record.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(string(source), "arena_demand_domain_record.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	errors := NewAnalyzerWithScalarPlanAndDepth(plan, AnalysisStandard).Analyze(parsed.Program)
	if len(errors) != 1 || errors[0].ID != diagnostics.ArenaDemandProofUnavailable ||
		!strings.Contains(errors[0].Message, "in Short") || !strings.Contains(errors[0].Message, "domain record") {
		t.Fatalf("want one unproven fit in Short, got %v", errors)
	}
}
