package main

import (
	"testing"

	"sec/internal/diagnostics"
)

// TestSelectDurationCLI preserves canonical S1153 occurrences for invalid
// timeout operands instead of an unregistered error or selectable-operation
// cascade. Source reparsing cannot turn a bare number into a duration.
// Rules: rules/concurrency/select.md — §30; rules/types/temporal.md — §5;
// rules/tooling/diagnostics.md — §§7–10.
func TestSelectDurationCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/select_duration/invalid.sec", "--diagnostic-format=json")
	doc := decodeOccurrenceDocument(t, output)
	if code != 3 || doc.Summary.Errors != 1 || len(doc.Occurrences) != 1 {
		t.Fatalf("wrong diagnostics: %d %s", code, output)
	}
	if doc.Occurrences[0].ID == nil || *doc.Occurrences[0].ID != diagnostics.DurationConversionInvalid {
		t.Fatal(output)
	}
}
