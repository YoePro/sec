package main

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// ownershipCodeActions offers an explicit-move repair only for a current
// compiler-owned implicit-copy diagnostic and a replacement accepted by Sema.
// All assembled source errors block the repair; fewer errors is not enough
// to prove that a new later use, borrow or cleanup violation was not introduced.
// Rules: rules/memory/copy_move.md — §29(1),(4);
// rules/tooling/lsp.md — "Safe fixes", "Document snapshots", "Target-aware analysis".
func ownershipCodeActions(uri string, text string, reported []diagnostic, overlays ...sourceOverlay) (actions []codeAction) {
	actions = []codeAction{}
	candidates := []diagnostic{}
	for _, diagnostic := range reported {
		if diagnostic.Code == diagnostics.ImplicitMoveDisallowed {
			candidates = append(candidates, diagnostic)
		}
	}
	if len(candidates) == 0 {
		return actions
	}
	overlay := firstSourceOverlay(overlays)
	baseline, complete := ownershipActionErrors(uri, text, overlay)
	if !complete {
		return actions
	}
	seen := map[lspRange]bool{}
	for _, reportedDiagnostic := range candidates {
		current, consumingParameter := false, false
		for _, error := range baseline {
			if error.ID != diagnostics.ImplicitMoveDisallowed || !diagnosticBelongsToSource(error, pathFromURI(uri)) {
				continue
			}
			canonical := semaDiagnosticWithSources(error, 1, uri, text, overlay)
			if canonical.Range == reportedDiagnostic.Range {
				current = true
				consumingParameter = error.Arguments["transfer_intent"] == sema.TransferIntentConsumingParameter
				break
			}
		}
		if !current {
			continue
		}
		edit, title, ok := ownershipMoveSyntaxEdit(text, reportedDiagnostic, consumingParameter)
		if !ok || seen[edit.Range] {
			continue
		}
		// Duplicate client diagnostics must not repeat the same Sema query,
		// including candidates whose consumption fails validation.
		seen[edit.Range] = true
		edited := applyTextEdits(text, []textEdit{edit})
		errors, complete := ownershipActionErrors(uri, edited, overlay)
		if !complete || len(errors) != 0 {
			continue
		}
		actions = append(actions, codeAction{Title: title, Kind: "quickfix", Diagnostics: []diagnostic{reportedDiagnostic},
			Edit: workspaceEdit{Changes: map[string][]textEdit{uri: {edit}}}})
	}
	return actions
}

// ownershipActionErrors reuses the compiler parser, module/import assembly and
// selected-target Sema with an authoritative replacement of the active overlay.
// Parse/import failure or a compiler panic cannot establish safe consumption.
// Errors from other assembled source files are retained rather than hidden by
// the document-only diagnostic projection used by ordinary LSP publication.
// Rules: rules/memory/copy_move.md — §29(4);
// rules/tooling/lsp.md — "Safe fixes", "Document snapshots", "Unknown facts".
func ownershipActionErrors(uri, text string, overlay sourceOverlay) (errors []sema.Error, complete bool) {
	snapshot := ownershipActionAnalysis(uri, text, overlay)
	return snapshot.errors, snapshot.complete
}

// ownershipActionSnapshot retains the canonical syntax and compiler facts used
// to prove a source edit; it is private to one code-action request.
type ownershipActionSnapshot struct {
	program  *ast.Program
	analyzer *sema.Analyzer
	errors   []sema.Error
	complete bool
}

// ownershipActionAnalysis shares the parse/import/target/overlay proof boundary
// between move and borrow actions. An incomplete or panicking analysis publishes
// no usable snapshot. Rules: rules/tooling/lsp.md §§5.3,9.4;
// rules/memory/borrowing.md §§22,32–33.
func ownershipActionAnalysis(uri, text string, overlay sourceOverlay) (snapshot ownershipActionSnapshot) {
	defer func() {
		if recover() != nil {
			snapshot = ownershipActionSnapshot{}
		}
	}()
	path := pathFromURI(uri)
	updated := sourceOverlay{Sources: map[string]string{}, Targets: overlay.Targets, workContext: overlay.workContext}
	for file, source := range overlay.Sources {
		updated.Sources[file] = source
	}
	if path != "" {
		updated.Sources[normalizedSourcePath(path)] = text
	}
	parsed := parser.New(lexer.NewWithFile(text, path)).Parse()
	if parsed.Fatal || len(parsed.Diagnostics) != 0 {
		return snapshot
	}
	if errors := prepareProgramForLSP(parsed.Program, path, updated); len(errors) != 0 {
		snapshot.errors = errors
		return snapshot
	}
	analyzer := newLSPAnalyzerWithOverlay(uri, parsed.Program, updated)
	snapshot.errors = analyzeCompilerSnapshot(analyzer, parsed.Program, updated)
	snapshot.program, snapshot.analyzer, snapshot.complete = parsed.Program, analyzer, true
	return snapshot
}

// ownershipMoveSyntaxEdit turns only the operator belonging to a verified
// implicit-move diagnostic into its explicit-move equivalent. The diagnostic
// is attached to the named source, so the immediately preceding token must be
// the ordinary declaration or assignment operator, or, for a call argument,
// `(` or `,`. A call argument gets `<-` only when the compiler proved the
// parameter consuming (consumingParameter); an ordinary by-value parameter
// leaves the choice between move, borrow and API change to the author.
// Semantic admission belongs to ownershipCodeActions; this helper alone
// establishes no ownership proof.
// Rules: rules/memory/copy_move.md — §§8.2,29(3–4).
func ownershipMoveSyntaxEdit(text string, reported diagnostic, consumingParameter bool) (textEdit, string, bool) {
	targetOffset := lineCharToOffset(text, reported.Range.Start.Line, reported.Range.Start.Character)
	l := lexer.New(text)
	previous := lexer.Token{}
	for {
		token := l.NextToken()
		if token.Type == lexer.EOF {
			return textEdit{}, "", false
		}
		if textPositionOffset(text, token.Line, token.Column) == targetOffset {
			var replacement, title string
			switch previous.Type {
			case lexer.DECLARE:
				replacement = ":<-"
				title = "Change := to :<- to move the value (source becomes unavailable)"
			case lexer.ASSIGN:
				replacement = "<-"
				title = "Change = to <- to move the value (source becomes unavailable)"
			case lexer.LPAREN, lexer.COMMA:
				if !consumingParameter {
					return textEdit{}, "", false
				}
				at := tokenRange(text, token).Start
				return textEdit{Range: lspRange{Start: at, End: at}, NewText: "<-"},
					"Insert <- to transfer ownership to the consuming parameter (source becomes unavailable)", true
			default:
				return textEdit{}, "", false
			}
			return textEdit{
				Range:   tokenRange(text, previous),
				NewText: replacement,
			}, title, true
		}
		previous = token
	}
}
