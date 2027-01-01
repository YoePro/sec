package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

// TestAllocationMentorContract covers the complete seven-category tooling
// contract at every analysis depth, preserving identities, source and repairs.
// Rules: rules/memory/allocation.md — §§23,24,28(1)–(4),29(4),30(7).
func TestAllocationMentorContract(t *testing.T) {
	fixtures, err := testsupport.LoadAllocationMentorFixtures("../../testdata/sema/allocation_mentor")
	if err != nil {
		t.Fatal(err)
	}
	if len(fixtures) != 7 {
		t.Fatal("incomplete category matrix")
	}
	for _, fixture := range fixtures {
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(fixture.Name+"/"+string(depth), func(t *testing.T) {
				selected, ok := target.Parse(fixture.Target)
				if !ok {
					t.Fatal(fixture.Target)
				}
				definition, _ := target.Find(selected)
				plan, err := definition.ScalarPlan()
				if err != nil {
					t.Fatal(err)
				}
				profile, err := target.ResolveTargetProfile(definition, "", "", "")
				if err != nil {
					t.Fatal(err)
				}
				parsed := parser.New(lexer.NewWithFile(fixture.Source, fixture.File)).Parse()
				if parsed.HasErrors {
					t.Fatal(parsed.Diagnostics)
				}
				a := NewAnalyzerWithScalarPlanAndDepth(definition.WithProfile(plan, profile), depth)
				errors := a.Analyze(parsed.Program)
				found := false
				for _, e := range errors {
					if e.ID != fixture.ID {
						continue
					}
					found = true
					if e.Severity != diagnostics.SeverityError || e.Line <= 0 || e.Column <= 0 || e.Help == "" {
						t.Fatalf("incomplete diagnostic: %+v", e)
					}
					for _, want := range fixture.Message {
						if !strings.Contains(e.Message, want) {
							t.Fatalf("message lacks %q: %+v", want, e)
						}
					}
					for _, want := range fixture.Help {
						if !strings.Contains(e.Help, want) {
							t.Fatalf("repair lacks %q: %+v", want, e)
						}
					}
					if fixture.Name == "noalloc" || fixture.Name == "isr" {
						if e.AllocationCause == nil {
							t.Fatal("lost policy root/cause")
						}
					}
				}
				if !found {
					t.Fatalf("missing %s: %v", fixture.ID, errors)
				}
			})
		}
	}
}
