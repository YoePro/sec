package main

import (
	"sec/internal/lexer"
	"sec/internal/sema"
)

// addSpawnTransfers shares Sema's accepted input provenance with LSP hover,
// filtered by selected sources and without claiming runtime creation success.
// Rules: rules/compiler/semantic_ir.md — §109(1–4);
// rules/compiler/compiler_analysis.md — §18(6),§61(2).
func (r *analyseReport) addSpawnTransfers(analyzer *sema.Analyzer, inSelection func(lexer.Token) bool) {
	for _, fact := range analyzer.SpawnTransfers() {
		if inSelection(fact.Source) {
			r.section("spawn transfers").add("%s at %s", fact.Display(), analysePosition(fact.Source))
		}
	}
}
