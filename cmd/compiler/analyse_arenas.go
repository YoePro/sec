package main

import (
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// addArenas shows source-qualified domain and epoch observations beside the
// existing allocation-context report, sharing the editor's canonical display.
// Selection limits presentation only and never changes safety validation.
// Rules: rules/compiler/semantic_ir.md — §109;
// rules/memory/arena.md — §122; rules/compiler/compiler_analysis.md — §§60,62.
func (r *analyseReport) addArenas(analyzer *sema.Analyzer, inSelection func(lexer.Token) bool) {
	var section *analyseSection
	for _, fact := range analyzer.ArenaFacts() {
		if !inSelection(fact.Source) {
			continue
		}
		if section == nil {
			section = r.section("arenas")
		}
		section.add("%s at %s: %s", fact.Name, analysePosition(fact.Source), strings.Join(fact.DisplayLines(), "; "))
	}
}
