package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuildInfoPlanTimeCLI checks registered JSON/human diagnostics before
// emission even when a concrete cross-target build snapshot is available.
// Rules: rules/compiler/compiler_known_members.md §113B(2)-(4);
// rules/tooling/diagnostics.md — structured diagnostics and mentor help.
func TestBuildInfoPlanTimeCLI(t *testing.T) {
	input, err := os.ReadFile("../../testdata/sema/build_info_plan_time_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	file := writeBuildInfoProject(t, buildInfoManifest)
	if err := os.WriteFile(file, input, 0600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"check", "emit-ir"} {
		artifact := filepath.Join(t.TempDir(), "invalid.ir")
		args := []string{command, "--target", "linux-arm64", file}
		if command == "emit-ir" {
			args = append(args, "-o", artifact)
		}
		stdout, output, code := runCLIForDiagnostics(t, append(args, "--diagnostic-format=json")...)
		doc := decodeOccurrenceDocument(t, output)
		if code != 3 || stdout != "" || doc.Summary.Errors != 1 || len(doc.Occurrences) != 1 {
			t.Fatalf("%s: %d %s %s", command, code, stdout, output)
		}
		occurrence := doc.Occurrences[0]
		if occurrence.ID == nil || *occurrence.ID != "S1118" || occurrence.Unregistered || occurrence.Name == nil ||
			*occurrence.Name != "attribute.argument-not-compile-time" || occurrence.Primary.Span.Start.Line != 3 ||
			len(occurrence.Help) != 1 || !strings.Contains(occurrence.Help[0].Text, "cannot determine its own CompilationPlan") ||
			!strings.Contains(output, "would be circular") || strings.Contains(output, "needs run-time execution") {
			t.Fatalf("lost plan dependency explanation: %s", output)
		}
		_, human, code := runCLIForDiagnostics(t, args...)
		if code != 3 || !strings.Contains(human, "[S1118]") || !strings.Contains(human, "would be circular") || !strings.Contains(human, "config.<name>") {
			t.Fatalf("human diagnostic: %d %s", code, human)
		}
		if _, err := os.Stat(artifact); !os.IsNotExist(err) {
			t.Fatal("invalid plan selection emitted an artifact", err)
		}
	}
}
