package main

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestSpawnExecutionRequirementsCLI verifies compile-time child mismatch and
// creator-side argument requirements without requiring concurrency lowering.
// Rules: rules/concurrency/spawn.md §§8(6),16(6); MD-138 T31-T36.
func TestSpawnExecutionRequirementsCLI(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
	}{{"valid", 0}, {"thread_invalid", 2}, {"thread_from_task_invalid", 1}, {"argument_invalid", 1}} {
		_, out, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/spawn_execution_requirements/"+tc.name+"/main.sec", "--diagnostic-format=json")
		if tc.count == 0 {
			if code != 0 {
				t.Fatal(tc.name, code, out)
			}
			continue
		}
		if code != 3 {
			t.Fatal(tc.name, code, out)
		}
		doc := decodeOccurrenceDocument(t, out)
		count := 0
		for _, d := range doc.Occurrences {
			wantID := diagnostics.SpawnExecutionRequirementMismatch
			if tc.name == "argument_invalid" {
				wantID = diagnostics.LogicalTaskContextRequired
			}
			if d.ID != nil && *d.ID == wantID {
				count++
				if len(d.Help) == 0 {
					t.Fatal(d)
				}
			}
		}
		if count != tc.count || strings.Contains(out, "child execution-contract facts") {
			t.Fatal(tc.name, out)
		}
	}
}
