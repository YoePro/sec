package main

import (
	"sec/internal/lexer"
	"sec/internal/sema"
	"strings"
)

// addLifetimes presents the same mandatory Sema facts as holder hover, at every
// analysis depth. Selection filters presentation only, never safety validation.
// Rules: rules/memory/lifetime_analysis.md — §§1(2),32.3,33.1–33.2;
// rules/compiler/compiler_analysis.md — §§60,62; rules/compiler/semantic_ir.md — §109.
func (r *analyseReport) addLifetimes(analyzer *sema.Analyzer, inSelection func(lexer.Token) bool) {
	var section *analyseSection
	for _, fact := range analyzer.LifetimeFacts() {
		if !inSelection(fact.HolderToken) {
			continue
		}
		if section == nil {
			section = r.section("lifetimes")
		}
		section.add("%s at %s: %s", fact.Holder, analysePosition(fact.HolderToken), strings.Join(fact.DisplayLines(), "; "))
	}
}
