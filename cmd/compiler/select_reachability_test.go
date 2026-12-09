package main

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestSelectDefaultReachabilityCLI checks registered branch diagnostics and
// role-specific related spans, and forbids partial IR for invalid selects.
// Rules: rules/concurrency/select.md — §34(3–5);
// rules/tooling/diagnostics.md — §§8–12; rules/compiler/compiler_pipeline.md — §34.
func TestSelectDefaultReachabilityCLI(t *testing.T) {
	const source = "../../testdata/sema/select_duration/unreachable_invalid.sec"
	for _, command := range []string{"check", "emit-ir"} {
		args := []string{command, source, "--diagnostic-format=json"}
		if command == "emit-ir" {
			args = append(args, "-o", "-")
		}
		stdout, output, code := runCLIForDiagnostics(t, args...)
		doc := decodeOccurrenceDocument(t, output)
		if code != 3 || stdout != "" || doc.Summary.Errors != 3 || len(doc.Occurrences) != 3 {
			t.Fatalf("%s: %d %q %s", command, code, stdout, output)
		}
		for _, issue := range doc.Occurrences {
			if issue.ID == nil || *issue.ID != diagnostics.UnreachableArm || issue.Unregistered || issue.Primary == nil || len(issue.Help) == 0 || len(issue.Related) != 1 || issue.Related[0].Message == nil || !strings.Contains(issue.Related[0].Message.Text, "branch") && !strings.Contains(issue.Related[0].Message.Text, "zero-duration after") {
				t.Fatalf("incomplete branch diagnostic: %+v", issue)
			}
		}
	}
}
