package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"sec/internal/sema"
	"testing"
)

// TestCanonicalFixProjection retains ordered UTF-16 edits and applicability.
// Rules: rules/tooling/diagnostics.md §§9,11; rules/tooling/lsp.md — Safe fixes.
func TestCanonicalFixProjection(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	path := pathFromURI(uri)
	for _, mode := range []diagnostics.FixApplicability{diagnostics.FixAutomatic, diagnostics.FixExplicitSafe, diagnostics.FixSuggestion} {
		f := diagnostics.DiagnosticFix{Title: diagnostics.DiagnosticMessage{Text: "Certified by producer", Arguments: map[string]string{"value": "Ω"}}, Applicability: mode, Edits: []diagnostics.TextEdit{
			{Span: diagnostics.SourceSpan{File: path, Start: diagnostics.SourcePosition{Line: 1, Column: 3}, End: diagnostics.SourcePosition{Line: 1, Column: 4}}, Replacement: "replacement"},
			{Span: diagnostics.SourceSpan{File: path, Start: diagnostics.SourcePosition{Line: 1, Column: 1}, End: diagnostics.SourcePosition{Line: 1, Column: 1}}, Replacement: "prefix"},
		}}
		d := semaDiagnosticWithSources(sema.Error{ID: diagnostics.InvalidExplicitMove, Line: 1, Column: 1, Fixes: []diagnostics.DiagnosticFix{f}}, 1, uri, "a😀b", sourceOverlay{})
		wire, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		var decoded diagnostic
		if err := json.Unmarshal(wire, &decoded); err != nil {
			t.Fatal(err)
		}
		d = decoded
		f.Title.Arguments["value"] = "mutated"
		actions := projectDiagnosticFixActions(uri, "a😀b", d)
		if len(actions) != 1 || actions[0].Data.Applicability != mode || actions[0].Data.Title.Arguments["value"] != "Ω" {
			t.Fatal(actions)
		}
		edits := actions[0].Edit.Changes[uri]
		if len(edits) != 2 || edits[0].Range.Start.Character != 3 || edits[0].Range.End.Character != 4 || edits[1].NewText != "prefix" {
			t.Fatal(edits)
		}
		if got := applyTextEdits("a😀b", edits); got != "prefixa😀replacement" {
			t.Fatal(got)
		}
		d.Data.Fixes[0].Edits[0].Span.End.Column = 99
		if len(projectDiagnosticFixActions(uri, "a😀b", d)) != 0 {
			t.Fatal("clamped out-of-bounds edit")
		}
	}
}

// TestCanonicalFixActionsRejectClientProof checks current source and untrusted data.
// Rules: rules/tooling/diagnostics.md §11(3–7); rules/tooling/lsp.md — Safe fixes.
func TestCanonicalFixActionsRejectClientProof(t *testing.T) {
	data, err := os.ReadFile("../../testdata/diagnostics/explicit_move_fix_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	text := string(data)
	reports := analyze(uri, text)
	var report diagnostic
	for _, d := range reports {
		if d.Code == diagnostics.InvalidExplicitMove {
			report = d
		}
	}
	if report.Data == nil || len(report.Data.Fixes) != 1 {
		t.Fatal(reports)
	}
	report.Data.Fixes[0].Applicability = diagnostics.FixAutomatic
	report.Data.Fixes[0].Edits = []diagnostics.TextEdit{{Replacement: "forged"}}
	actions := canonicalDiagnosticFixActions(uri, text, []diagnostic{report}, sourceOverlay{})
	if len(actions) != 1 || actions[0].Data.Applicability != diagnostics.FixSuggestion || actions[0].Disabled == nil || len(actions[0].Edit.Changes) != 0 {
		t.Fatal(actions)
	}
	report.Range.Start.Character++
	if len(canonicalDiagnosticFixActions(uri, text, []diagnostic{report}, sourceOverlay{})) != 0 {
		t.Fatal("accepted stale diagnostic")
	}
	if len(canonicalDiagnosticFixActions(uri, "module main\n", []diagnostic{report}, sourceOverlay{})) != 0 {
		t.Fatal("accepted resolved diagnostic")
	}
}

// TestCanonicalFixUnavailableEdit keeps suggestions and cross-file payloads
// visible without turning missing proof/source into an executable edit.
// Rules: rules/tooling/diagnostics.md §11(3–7); rules/tooling/lsp.md — Safe fixes.
func TestCanonicalFixUnavailableEdit(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	f := diagnostics.DiagnosticFix{Title: diagnostics.DiagnosticMessage{Text: "Review"}, Applicability: diagnostics.FixSuggestion}
	d := diagnostic{Data: &diagnosticData{Fixes: []diagnostics.DiagnosticFix{f}}}
	actions := projectDiagnosticFixActions(uri, "source", d)
	if len(actions) != 1 || actions[0].Disabled == nil || len(actions[0].Edit.Changes) != 0 {
		t.Fatal(actions)
	}
	f.Applicability = diagnostics.FixAutomatic
	d.Data.Fixes[0] = f
	if len(projectDiagnosticFixActions(uri, "source", d)) != 0 {
		t.Fatal("automatic fix without edits")
	}
	f.Edits = []diagnostics.TextEdit{{Span: diagnostics.SourceSpan{File: "other.sec", Start: diagnostics.SourcePosition{Line: 1, Column: 1}, End: diagnostics.SourcePosition{Line: 1, Column: 2}}, Replacement: "other"}}
	d.Data.Fixes[0] = f
	actions = projectDiagnosticFixActions(uri, "source", d)
	if len(actions) != 1 || actions[0].Disabled == nil || len(actions[0].Data.Edits) != 1 || len(actions[0].Edit.Changes) != 0 {
		t.Fatal(actions)
	}
}
