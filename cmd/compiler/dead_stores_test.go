package main

import (
	"testing"

	"sec/internal/diagnostics"
)

// Rules: rules/tooling/diagnostics.md §§9,14,21(2a),21(7)-(10).
func TestDeadStoresCLI(t *testing.T) {
	const file = "../../testdata/tooling/dead_store_invalid.sec"
	_, output, code := runCLIForDiagnostics(t, "sema", "--diagnostic-format", "json", file)
	if code != 3 {
		t.Fatalf("exit %d: %s", code, output)
	}
	doc := decodeOccurrenceDocument(t, output)
	if doc.Summary.Errors != 7 || len(doc.Occurrences) != 7 {
		t.Fatal(doc)
	}
	for _, value := range doc.Occurrences {
		if value.ID == nil || *value.ID != diagnostics.DeadStore || value.Class != diagnostics.ClassSource ||
			value.Severity != diagnostics.SeverityError || value.Unregistered || value.Arguments["binding"] == "" ||
			value.Primary == nil || value.Primary.Span.File != file || len(value.Related) != 1 ||
			value.Related[0].Message == nil || value.Related[0].Message.Text != "overwriting assignment" || len(value.Help) != 1 {
			t.Fatal(value)
		}
	}
}
