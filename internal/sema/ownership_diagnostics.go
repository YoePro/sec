package sema

import (
	"fmt"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportInvalidExplicitMove reports an explicit move or consuming operation
// whose source is not a reusable, addressable, independently tracked owned
// Place, or whose destination cannot take ownership. help names the practical
// correction for the specific shape, retained as an intent-only Suggestion
// without invented concrete edits or an equivalence proof.
// Rules: rules/memory/ownership.md — §§ 10–14, 18; rules/tooling/diagnostics.md — §§ 9, 11, 12.
func (a *Analyzer) reportInvalidExplicitMove(token lexer.Token, help string, format string, args ...any) {
	before := len(a.errors)
	a.addErrorAtTokenWithMetadata(token, diagnostics.InvalidExplicitMove, help, format, args...)
	if len(a.errors) > before && help != "" {
		// Ownership changes require programmer intent; no edit or safety proof is invented.
		a.errors[len(a.errors)-1].Fixes = []diagnostics.DiagnosticFix{{
			Title:         diagnostics.DiagnosticMessage{Key: "ownership.invalid-explicit-move.fix", Text: help},
			Applicability: diagnostics.FixSuggestion, Edits: []diagnostics.TextEdit{},
		}}
	}
}

// Practical corrections shared by several explicit-move shapes.
const (
	moveNeedsPlaceHelp       = "`<-` moves out of a named Place: store the value in a local binding first and move the binding, or drop `<-` for a fresh temporary, which needs no marker."
	moveNeedsTrackedHelp     = "Only independently tracked local storage can be moved out piece by piece: move the whole containing value, or restructure so the part is its own local binding."
	moveOutOfPackHelp        = "A variadic pack lives for the whole invocation and cannot give up elements: borrow the element, copy a copyable element, or take the value as an ordinary owning parameter."
	moveIndexedExtractedHelp = "Indexed extraction is not available: move the containing value, or use a collection operation that removes and returns the element."
	moveFixedElementHelp     = "Sec 0.1.x moves a fixed array only as a whole, also when the index is constant. Move the whole array, borrow the element with ref, or keep the values in a struct, whose fields can be moved out one at a time."
)

// reportOverlappingTransfer reports a move into overlapping storage; previous
// is the earlier transfer of the overlapping storage when there is one.
// Rules: rules/memory/ownership.md — § 14 "Call transfer commit"; rules/tooling/diagnostics.md — §§ 9, 12.
func (a *Analyzer) reportOverlappingTransfer(token lexer.Token, previous *lexer.Token, help string, format string, args ...any) {
	endLine, endColumn := token.EndPosition()
	diagnostic := Error{
		ID: diagnostics.OverlappingTransfer, Severity: diagnostics.SeverityError,
		Message: fmt.Sprintf(format, args...), Help: help,
		File: token.File, Line: token.Line, Column: token.Column,
		EndLine: endLine, EndColumn: endColumn,
	}
	if previous != nil && previous.Line > 0 {
		diagnostic.PreviousFile, diagnostic.PreviousLine, diagnostic.PreviousColumn = previous.File, previous.Line, previous.Column
		diagnostic.RelatedLabel = "overlapping storage already selected for transfer here"
	}
	a.appendError(diagnostic)
}

// reportInvalidParameterMode reports consuming, reference and variadic
// parameter modes that cannot combine.
// Rules: rules/declarations/functions.md — §§ 9, 28, 36; rules/declarations/lambda-functions.md — §§ 4, 30;
// rules/tooling/diagnostics.md — § 12.
func (a *Analyzer) reportInvalidParameterMode(token lexer.Token, format string, args ...any) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.InvalidParameterMode,
		"A parameter takes ownership (`->name: T`), borrows (`name: ref T` or `ref mut T`) or collects a variadic tail, one at a time: remove `->` to borrow, or remove `ref` to take ownership.",
		format, args...)
}

// reportResourceOpenAtScopeExit reports an owned close-tracked resource that
// is neither closed nor transferred when its scope ends.
// Rules: rules/memory/destruction.md — §§ 4, 5; rules/tooling/diagnostics.md — § 12.
func (a *Analyzer) reportResourceOpenAtScopeExit(token lexer.Token, resource, name string) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.ResourceOpenAtScopeExit,
		fmt.Sprintf("Call %[1]s.Close() on every path before the scope ends (a `defer %[1]s.Close()` right after opening covers early returns), or return %[1]s to transfer the obligation to the caller.", name),
		"owned %s %s is still open at scope exit; call %s.Close() or return it to transfer ownership", resource, name, name)
}
