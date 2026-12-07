package main

import (
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"unicode/utf8"
)

// canonicalDiagnosticFixActions rebuilds compiler facts for the current overlay.
// Client diagnostic data is not a proof or a source of executable edits.
// Rules: rules/tooling/diagnostics.md §11; rules/tooling/lsp.md — Safe fixes.
func canonicalDiagnosticFixActions(uri, text string, reported []diagnostic, overlay sourceOverlay) []codeAction {
	wanted := false
	for _, d := range reported {
		if d.Data != nil && len(d.Data.Fixes) > 0 {
			wanted = true
		}
	}
	if !wanted {
		return nil
	}
	snapshot := ownershipActionAnalysis(uri, text, overlay)
	if !snapshot.complete {
		return nil
	}
	current := snapshot.errors
	if snapshot.analyzer != nil {
		current = append(current, snapshot.analyzer.Warnings()...)
	}
	var actions []codeAction
	for _, err := range current {
		if !diagnosticBelongsToSource(err, pathFromURI(uri)) {
			continue
		}
		d := semaDiagnosticWithSources(err, 1, uri, text, overlay)
		if !currentUnitDiagnostic(d, reported) {
			continue
		}
		actions = append(actions, projectDiagnosticFixActions(uri, text, d)...)
	}
	return actions
}

// projectDiagnosticFixActions converts only compiler-owned payloads. Suggestion
// edits remain explicit quick fixes; advice without edits is visibly disabled.
// Cross-document payloads remain intact in data but require separate review.
// Rules: rules/tooling/diagnostics.md §§9,11(3–9); rules/tooling/lsp.md — Safe fixes.
func projectDiagnosticFixActions(uri, text string, d diagnostic) []codeAction {
	if d.Data == nil {
		return nil
	}
	var actions []codeAction
	for _, f := range diagnostics.CloneFixes(d.Data.Fixes) {
		if f.Validate() != nil {
			continue
		}
		action := codeAction{Title: f.Title.Text, Kind: "quickfix", Diagnostics: []diagnostic{d}, Data: &f, Edit: workspaceEdit{Changes: map[string][]textEdit{}}}
		if action.Title == "" {
			action.Title = f.Title.Key
			action.Disabled = &codeActionDisabled{Reason: "The fix title requires a message renderer before it can be offered as an executable action."}
		}
		if len(f.Edits) == 0 {
			action.Disabled = &codeActionDisabled{Reason: "Programmer judgement is required; this suggestion has no concrete edit."}
		}
		valid := true
		for _, e := range f.Edits {
			if normalizedSourcePath(e.Span.File) != normalizedSourcePath(pathFromURI(uri)) {
				action.Disabled = &codeActionDisabled{Reason: "This fix includes another document; review its canonical edits before applying."}
				action.Edit.Changes = map[string][]textEdit{}
				break
			}
			a, b := e.Span.Start, e.Span.End
			first, ok1 := physicalLine(text, a.Line-1)
			last, ok2 := physicalLine(text, b.Line-1)
			if !ok1 || !ok2 || a.Column > utf8.RuneCountInString(first)+1 || b.Column > utf8.RuneCountInString(last)+1 {
				valid = false
				break
			}
			start := diagnosticTokenStart(text, lexer.Token{Line: a.Line, Column: a.Column})
			end := diagnosticTokenStart(text, lexer.Token{Line: b.Line, Column: b.Column})
			action.Edit.Changes[uri] = append(action.Edit.Changes[uri], textEdit{Range: lspRange{Start: start, End: end}, NewText: e.Replacement})
		}
		if action.Disabled != nil {
			action.Edit.Changes = map[string][]textEdit{}
		}
		if valid {
			actions = append(actions, action)
		}
	}
	return actions
}
