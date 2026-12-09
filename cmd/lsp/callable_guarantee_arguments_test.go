package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestCallableGuaranteeArgumentsLSP projects Sema argument validation with
// stable IDs, help and related source, and invalidates it on an unsaved edit.
// Rules: rules/foundations/attributes.md — §§72(6),96(3);
// rules/tooling/lsp.md — Diagnostics, Snapshots.
func TestCallableGuaranteeArgumentsLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/callable_guarantee_arguments_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	uri := uriFromPath(filepath.Join(t.TempDir(), "callable-guarantees.sec"))
	seen := map[string]bool{}
	count := 0
	for _, issue := range analyze(uri, source) {
		if issue.Severity != 1 {
			continue
		}
		count++
		switch issue.Code {
		case diagnostics.AttributeInvalidArgument:
			seen[diagnostics.AttributeInvalidArgument] = true
			if issue.Range.Start != offsetPosition(source, strings.Index(source, "-1")) || !strings.Contains(issue.Message, "nonnegative") {
				t.Fatal(issue)
			}
		case diagnostics.AttributeDuplicate:
			seen[diagnostics.AttributeDuplicate] = true
			if len(issue.RelatedInformation) != 1 {
				t.Fatal(issue)
			}
		default:
			t.Fatal("unexpected cascade", issue)
		}
	}
	if count != 2 || len(seen) != 2 {
		t.Fatal(count, seen)
	}
	lines := []string{}
	for _, line := range strings.Split(source, "\n") {
		if !strings.HasPrefix(line, "@") {
			lines = append(lines, line)
		}
	}
	for _, issue := range analyze(uri, strings.Join(lines, "\n")) {
		if issue.Severity == 1 {
			t.Fatal("stale attribute diagnostics", issue)
		}
	}
}
