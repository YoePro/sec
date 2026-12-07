package main

import (
	"bytes"
	"reflect"
	"sec/internal/diagnostics"
	"sec/internal/sema"
	"testing"
)

// TestDiagnosticFixOccurrence transports every applicability without deriving proof.
// Rules: rules/tooling/diagnostics.md §§11,14.
func TestDiagnosticFixOccurrence(t *testing.T) {
	for _, mode := range []diagnostics.FixApplicability{diagnostics.FixAutomatic, diagnostics.FixExplicitSafe, diagnostics.FixSuggestion} {
		fixes := []diagnostics.DiagnosticFix{{Title: diagnostics.DiagnosticMessage{Text: "Producer-certified fix", Arguments: map[string]string{}}, Applicability: mode, Edits: []diagnostics.TextEdit{
			{Span: diagnostics.SourceSpan{File: "z.sec", Start: diagnostics.SourcePosition{Line: 2, Column: 1}, End: diagnostics.SourcePosition{Line: 2, Column: 2}}, Replacement: "Ω"},
			{Span: diagnostics.SourceSpan{File: "a.sec", Start: diagnostics.SourcePosition{Line: 1, Column: 1}, End: diagnostics.SourcePosition{Line: 1, Column: 1}}, Replacement: ""},
		}}}
		var output bytes.Buffer
		r := &diagnosticReporter{format: diagnosticFormatJSON, output: &output}
		r.semaDiagnostic(sema.Error{ID: diagnostics.InvalidExplicitMove, Fixes: fixes}, "error\n")
		fixes[0].Title.Text = "mutated"
		r.finish()
		got := decodeOccurrenceDocument(t, output.String()).Occurrences[0].Fixes
		fixes[0].Title.Text = "Producer-certified fix"
		if !reflect.DeepEqual(got, fixes) {
			t.Fatalf("lost fix payload: %+v", got)
		}
	}
}

// TestExplicitMoveFixCLI checks real source through the ordinary compiler command.
// Rules: rules/tooling/diagnostics.md §§11,14.
func TestExplicitMoveFixCLI(t *testing.T) {
	_, stderr, status := runCLIForDiagnostics(t, "sema", "--diagnostic-format", "json", "../../testdata/diagnostics/explicit_move_fix_invalid.sec")
	if status != 3 {
		t.Fatalf("status %d: %s", status, stderr)
	}
	found := false
	for _, e := range decodeOccurrenceDocument(t, stderr).Occurrences {
		if e.ID != nil && *e.ID == diagnostics.InvalidExplicitMove {
			found = true
			if len(e.Fixes) != 1 || e.Fixes[0].Applicability != diagnostics.FixSuggestion || len(e.Fixes[0].Edits) != 0 {
				t.Fatal(e)
			}
		}
	}
	if !found {
		t.Fatal(stderr)
	}
}

// TestDiagnosticFixCatalog exposes the complete nested schema with stable modes.
// Rules: rules/tooling/diagnostics.md §§11,13(4).
func TestDiagnosticFixCatalog(t *testing.T) {
	c := buildDiagnosticCatalog()
	if len(c.DiagnosticFixFields) != 3 || len(c.TextEditFields) != 2 || !reflect.DeepEqual(c.FixApplicabilities, []diagnostics.FixApplicability{diagnostics.FixAutomatic, diagnostics.FixExplicitSafe, diagnostics.FixSuggestion}) {
		t.Fatal(c.DiagnosticFixFields, c.TextEditFields, c.FixApplicabilities)
	}
	c.DiagnosticFixFields[0].Name = "mutated"
	if buildDiagnosticCatalog().DiagnosticFixFields[0].Name != "Title" {
		t.Fatal("shared catalog slice")
	}
}
