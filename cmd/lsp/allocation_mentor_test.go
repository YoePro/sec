package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestAllocationMentorLSP validates the complete shared mentor matrix in active
// editor analysis, preserving IDs, error severity, owning spans and repair text.
// Rules: rules/memory/allocation.md — §§28–30; rules/tooling/lsp.md — shared diagnostic model.
func TestAllocationMentorLSP(t *testing.T) {
	fixtures, err := testsupport.LoadAllocationMentorFixtures("../../testdata/sema/allocation_mentor")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		t.Run(fixture.Name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "main.sec")
			if err := os.WriteFile(path, []byte(fixture.Source), 0600); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, e := range analyze(uriFromPath(path), fixture.Source) {
				if e.Code != fixture.ID {
					continue
				}
				found = true
				if e.Severity != 1 || e.Range.End == e.Range.Start {
					t.Fatalf("lost owning diagnostic: %+v", e)
				}
				for _, want := range append(append([]string{}, fixture.Message...), fixture.Help...) {
					if !strings.Contains(e.Message, want) {
						t.Fatalf("editor diagnostic lacks %s: %+v", want, e)
					}
				}
				if fixture.Name == "noalloc" || fixture.Name == "isr" {
					if len(e.RelatedInformation) == 0 {
						t.Fatal("lost allocation cause navigation", e)
					}
				}
			}
			if !found {
				t.Fatalf("missing %s", fixture.ID)
			}
		})
	}
}
