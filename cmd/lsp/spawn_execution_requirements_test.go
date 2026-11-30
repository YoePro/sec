package main

import (
	"os"
	"testing"

	"sec/internal/diagnostics"
)

// TestSpawnExecutionRequirementsLSP projects canonical child/creator checks to
// editor diagnostics. Rules: rules/concurrency/spawn.md §§8(6),16(6); MD-138 T31-T36.
func TestSpawnExecutionRequirementsLSP(t *testing.T) {
	for _, tc := range []struct {
		name string
		want int
	}{{"valid", 0}, {"thread_invalid", 2}, {"thread_from_task_invalid", 1}, {"argument_invalid", 1}} {
		data, err := os.ReadFile("../../testdata/sema/spawn_execution_requirements/" + tc.name + "/main.sec")
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, d := range analyze("file:///spawn-execution-requirements/main.sec", string(data)) {
			if d.Severity != 1 {
				continue
			}
			count++
			wantID := diagnostics.SpawnExecutionRequirementMismatch
			if tc.name == "argument_invalid" {
				wantID = diagnostics.LogicalTaskContextRequired
			}
			if d.Code != wantID {
				t.Fatal(tc.name, d)
			}
		}
		if count != tc.want {
			t.Fatalf("%s: errors=%d want=%d", tc.name, count, tc.want)
		}
	}
}
