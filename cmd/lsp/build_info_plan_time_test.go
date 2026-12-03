package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuildInfoPlanTimeLSP preserves the compiler's plan-time exclusion and
// corrective explanation, then drops it when the unsaved selection is fixed.
// Rules: rules/compiler/compiler_known_members.md §113B(2);
// rules/tooling/lsp.md — diagnostics from shared compiler facts.
func TestBuildInfoPlanTimeLSP(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/build_info_plan_time_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	count := 0
	for _, problem := range analyze(uri, string(source)) {
		if problem.Severity != 1 {
			continue
		}
		count++
		if problem.Code != "S1118" || problem.Range.Start.Line != 2 || problem.Range.End.Character <= problem.Range.Start.Character ||
			!strings.Contains(problem.Message, "would be circular") || !strings.Contains(problem.Message, "config.<name>") ||
			!strings.Contains(problem.Message, "semantic compile-time evaluation") || strings.Contains(problem.Message, "needs run-time execution") {
			t.Fatalf("lost canonical diagnostic: %+v", problem)
		}
	}
	if count != 1 {
		t.Fatalf("got %d errors, want exactly one", count)
	}
	fixed := strings.Replace(string(source), "BuildInfo.Current().VersionMajor == 1", "true", 1)
	for _, problem := range analyze(uri, fixed) {
		if problem.Severity == 1 {
			t.Fatal("stale selection diagnostic after an unsaved fix", problem)
		}
	}
}
