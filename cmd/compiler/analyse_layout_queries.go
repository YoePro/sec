package main

import (
	"sec/internal/lexer"
	"sec/internal/sema"
)

// addLayoutQueries presents every static type layout query with the same
// description as hover; an unresolved query stays unresolved.
// Rules: rules/compiler/compiler_known_members.md — § 15(4);
// rules/memory/layout.md — §§ 7, 33-35.
func (r *analyseReport) addLayoutQueries(analyzer *sema.Analyzer, inSelection func(lexer.Token) bool) {
	var section *analyseSection
	for _, fact := range analyzer.LayoutQueryFacts() {
		if !inSelection(fact.Source) {
			continue
		}
		if section == nil {
			section = r.section("layout queries")
		}
		section.add("%s at %s", fact.Display(), analysePosition(fact.Source))
	}
}
