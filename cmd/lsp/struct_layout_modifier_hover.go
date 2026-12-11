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
//   - rules/compiler/compile_time_evaluation.md — § 4(6)
func structLayoutModifierHover(analyzer *sema.Analyzer, token lexer.Token) string {
	if analyzer == nil {
		return ""
	}
	fact, ok := analyzer.StructLayoutModifierAt(token.File, token.Line, token.Column)
	if !ok {
		return ""
	}
	text := "\n\n**Layout modifier** `" + fact.Spelling + "` on " + fact.Owner + "\n\n" + fact.Meaning + "."
	// compile_time_evaluation.md § 4(6): a generic-dependent argument lists
	// the value Sema evaluated for each concrete specialization.
	for _, specialization := range fact.Specializations {
		text += "\n- `" + specialization + "`"
	}
	return text
}
