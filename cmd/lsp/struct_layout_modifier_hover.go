package main

import (
	"sec/internal/lexer"
	"sec/internal/sema"
)

// structLayoutModifierHover presents the validated MD-019 layout modifier
// under the cursor from Sema's fact; it never re-evaluates the argument.
//
// Rules:
//   - rules/declarations/struct.md — § 15A
//   - rules/foundations/grammar.md — § 19(1)
func structLayoutModifierHover(analyzer *sema.Analyzer, token lexer.Token) string {
	if analyzer == nil {
		return ""
	}
	fact, ok := analyzer.StructLayoutModifierAt(token.File, token.Line, token.Column)
	if !ok {
		return ""
	}
	return "\n\n**Layout modifier** `" + fact.Spelling + "` on " + fact.Owner + "\n\n" + fact.Meaning + "."
}
