package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// diagnosticStep is one source location that explains a diagnostic.
type diagnosticStep struct {
	token lexer.Token
	label string
}

// explainError adds source steps to the error just reported at token. An error
// that was not recorded there, because it repeats an earlier one, gets none.
// Rules: rules/tooling/diagnostics.md — §§ 8(2), 9(1)-(7).
func (a *Analyzer) explainError(id string, token lexer.Token, steps ...diagnosticStep) {
	if len(a.errors) == 0 {
		return
	}
	err := &a.errors[len(a.errors)-1]
	if err.ID != id || err.File != token.File || err.Line != token.Line || err.Column != token.Column {
		return
	}
	for _, step := range steps {
		if step.token.Line == 0 {
			continue
		}
		endLine, endColumn := step.token.EndPosition()
		err.Related = append(err.Related, RelatedLocation{File: step.token.File, Line: step.token.Line, Column: step.token.Column,
			EndLine: endLine, EndColumn: endColumn, Label: step.label})
	}
}

// explainAuthority names the declaration that limits what a rejected write,
// borrow or move may do through expr: an immutable binding, or a reference
// that lends its referent.
// Rules: rules/tooling/diagnostics.md — § 9(1)-(7); rules/memory/borrowing.md — §§ 7, 14.4.
func (a *Analyzer) explainAuthority(id string, token lexer.Token, expr ast.Expression) {
	name, rooted := borrowRootName(expr)
	if !rooted {
		return
	}
	symbol, known := a.symbols.lookup(name)
	if !known {
		return
	}
	label := name + " is declared here without mut"
	switch {
	case symbol.Type.Kind == ReferenceType && symbol.Type.ReferenceMutable:
		label = name + " only borrows its referent"
	case symbol.Type.Kind == ReferenceType:
		label = name + " is a shared reference"
	case symbol.Mutable:
		return
	}
	a.explainError(id, token, diagnosticStep{symbol.Token, label})
}
