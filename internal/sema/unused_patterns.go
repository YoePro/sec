package sema

import (
	"sort"

	"sec/internal/diagnostics"
)

// reportUnusedPatternBindings rejects a for-loop, match-arm (payload or named
// field), select-branch or try-handler binding whose value no read, move,
// borrow, capture or discard ever reaches: S3101, like an unused `let mut`
// (owner decision 2026-12-09). `_` is the explicit non-binding form where the
// pattern allows it, and `discard name` documents intentional non-use. A
// binding owning a value with observable destruction is exempt (§ 22(3)).
// Only user sources are reported, under the shared reportUnusedDeclarations
// guard.
// Rules: rules/tooling/diagnostics.md — §§ 22(1)-(3), 22(5a); rules/control-flow/discard.md — § 28.
func (a *Analyzer) reportUnusedPatternBindings() {
	if len(a.patternBindings) == 0 {
		return
	}
	used := map[sourceTokenKey]bool{}
	for use, definitions := range a.definitionTokens {
		if len(definitions) != 1 {
			continue
		}
		if definition := sourceTokenLocation(definitions[0]); definition != use {
			used[definition] = true
		}
	}
	tokens := append(a.patternBindings[:0:0], a.patternBindings...)
	sort.SliceStable(tokens, func(i, j int) bool {
		if tokens[i].File != tokens[j].File {
			return tokens[i].File < tokens[j].File
		}
		if tokens[i].Line != tokens[j].Line {
			return tokens[i].Line < tokens[j].Line
		}
		return tokens[i].Column < tokens[j].Column
	})
	reported := map[sourceTokenKey]bool{}
	for _, token := range tokens {
		key := sourceTokenLocation(token)
		if token.Line == 0 || reported[key] || used[key] || token.Lexeme == "_" || !a.userSource(token) {
			continue
		}
		binding, resolved := a.bindingFacts[key]
		if !resolved || binding.Kind != BindingLocal || destructionIsObservable(binding.Type) {
			continue
		}
		reported[key] = true
		a.addErrorAtTokenWithMetadata(token, diagnostics.UnusedLocalVariable,
			"Use the binding, bind `_` where the pattern allows it, or write `discard "+token.Lexeme+"` in the body to document that it is intentionally unused.",
			"pattern binding %s is declared but its value is never used", token.Lexeme)
	}
}
