package main

import (
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestAllocationMentorCLI verifies the whole allocation mentor contract through
// real CLI JSON and human output, retaining owning IDs, sites and practical help.
// Rules: rules/memory/allocation.md — §§28–30; rules/tooling/diagnostics.md — §§8–10,14.
func TestAllocationMentorCLI(t *testing.T) {
	fixtures, err := testsupport.LoadAllocationMentorFixtures("../../testdata/sema/allocation_mentor")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		t.Run(fixture.Name, func(t *testing.T) {
			_, output, code := runCLIForDiagnostics(t, "check", fixture.File, "--target", fixture.Target, "--diagnostic-format=json")
			if code == 0 {
				t.Fatal("invalid allocation accepted", output)
			}
			doc := decodeOccurrenceDocument(t, output)
			found := false
			for _, e := range doc.Occurrences {
				if e.ID == nil || *e.ID != fixture.ID {
					continue
				}
				found = true
				if e.Unregistered || e.Primary == nil || e.Primary.Span.Start.Line <= 0 || len(e.Help) == 0 {
					t.Fatalf("incomplete occurrence: %+v", e)
				}
				for _, want := range fixture.Message {
					if !strings.Contains(e.Message.Text, want) {
						t.Fatalf("message lacks %s: %+v", want, e)
					}
				}
				help := ""
				for _, part := range e.Help {
					help += part.Text + " "
				}
				for _, want := range fixture.Help {
					if !strings.Contains(help, want) {
						t.Fatalf("repair lacks %s: %+v", want, e)
					}
				}
			}
			if !found {
				t.Fatalf("missing %s: %s", fixture.ID, output)
			}
			// All categories exercise the shared JSON projection. These two
			// also cover the generic human help renderer without repeating
			// a complete compiler invocation for every identical formatter.
			if fixture.Name != "context" && fixture.Name != "overflow" {
				return
			}
			_, human, humanCode := runCLIForDiagnostics(t, "check", fixture.File, "--target", fixture.Target)
			if humanCode != code {
				t.Fatal("formats disagree", humanCode, code)
			}
			for _, want := range append(append([]string{}, fixture.Message...), fixture.Help...) {
				if !strings.Contains(human, want) {
					t.Fatalf("human output lacks %s: %s", want, human)
				}
			}
		})
	}
}
