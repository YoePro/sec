package diagnostics

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestDiagnosticFixSchema checks all three contracts and lossless ordered edits.
// Rules: rules/tooling/diagnostics.md §§9–11.
func TestDiagnosticFixSchema(t *testing.T) {
	edits := []TextEdit{
		{Span: SourceSpan{File: "b.sec", Start: SourcePosition{2, 3}, End: SourcePosition{2, 3}}, Replacement: "insert"},
		{Span: SourceSpan{File: "a.sec", Start: SourcePosition{1, 1}, End: SourcePosition{1, 2}}, Replacement: ""},
	}
	for _, mode := range []FixApplicability{FixAutomatic, FixExplicitSafe, FixSuggestion} {
		f := DiagnosticFix{Title: DiagnosticMessage{Key: "fix.title", Text: "Change source", Arguments: map[string]string{"name": "Ω"}}, Applicability: mode, Edits: edits}
		if err := f.Validate(); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		var decoded DiagnosticFix
		if err := json.Unmarshal(b, &decoded); err != nil || !reflect.DeepEqual(f, decoded) {
			t.Fatal(string(b), err)
		}
		copy := CloneFixes([]DiagnosticFix{f})
		copy[0].Edits[0].Replacement = "mutated"
		copy[0].Title.Arguments["name"] = "mutated"
		if f.Edits[0].Replacement != "insert" || f.Title.Arguments["name"] != "Ω" {
			t.Fatal("shared payload")
		}
		f.Edits = nil
		if (f.Validate() == nil) != (mode == FixSuggestion) {
			t.Fatal("wrong empty-edit admission", mode)
		}
	}
	for _, f := range []DiagnosticFix{
		{Title: DiagnosticMessage{Text: "Fix"}, Applicability: "safe"},
		{Applicability: FixSuggestion},
		{Title: DiagnosticMessage{Text: "Fix"}, Applicability: FixAutomatic, Edits: []TextEdit{{}}},
		{Title: DiagnosticMessage{Text: "Fix"}, Applicability: FixSuggestion, Edits: []TextEdit{{Span: SourceSpan{File: "a.sec", Start: SourcePosition{2, 2}, End: SourcePosition{1, 1}}}}},
	} {
		if f.Validate() == nil {
			t.Fatal("malformed fix admitted", f)
		}
	}
}
