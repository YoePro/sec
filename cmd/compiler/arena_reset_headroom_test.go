package main

import (
	"testing"

	"sec/internal/diagnostics"
)

// withoutArenaHeadroomAdvice drops the configurable MD-153 A2013 advice so
// tests about other Arena diagnostics keep counting only their own
// occurrences.
func withoutArenaHeadroomAdvice(doc occurrenceDocument) occurrenceDocument {
	kept := doc.Occurrences[:0:0]
	for _, occurrence := range doc.Occurrences {
		if occurrence.ID != nil && *occurrence.ID == diagnostics.ArenaResetHeadroomUnproven {
			doc.Summary.Information--
			continue
		}
		kept = append(kept, occurrence)
	}
	doc.Occurrences = kept
	return doc
}

// The CLI reports A2013 once, as information, at the unguarded Reset only;
// the guarded Reset is proven and the program stays valid (exit 0); the JSON
// occurrence carries the registered identity, message and help (T21, T48,
// T56). Policy promotion is covered in Sema (TestArenaResetHeadroomAdvisoryPolicy).
// Rules: rules/memory/arena.md — § 132(9); rules/tooling/diagnostics.md — § 31B.
func TestArenaResetHeadroomAdviceCLI(t *testing.T) {
	path := "../../testdata/sema/arena_reset_headroom/advice.sec"
	_, output, code := runCLIForDiagnostics(t, "check", path, "--diagnostic-format=json")
	if code != 0 {
		t.Fatal(code, output)
	}
	doc := decodeOccurrenceDocument(t, output)
	if len(doc.Occurrences) != 1 || doc.Summary.Information != 1 || doc.Summary.Errors != 0 {
		t.Fatal(output)
	}
	advice := doc.Occurrences[0]
	if advice.ID == nil || *advice.ID != diagnostics.ArenaResetHeadroomUnproven || advice.Severity != "information" || advice.Primary == nil || advice.Primary.Span.Start.Line != 9 ||
		advice.Message.Text != "Cannot prove that this Arena.Reset() has sufficient validity epoch headroom." || len(advice.Help) != 1 {
		t.Fatalf("A2013 occurrence: %+v", advice)
	}
}
