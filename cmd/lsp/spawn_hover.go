package main

import (
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// spawnResultHover explains a spawn keyword from Sema's resolved result
// typing: the child's normal result T (inferred from a block's explicit
// returns, or declared by the spawned callable), the raw creation Result and
// the successful handle. It never recomputes the inference.
// Rules: rules/concurrency/spawn.md §§ 2(3), 3A, 25(5); rules/tooling/lsp.md — "Hover", "One semantic source of truth".
func spawnResultHover(analyzer *sema.Analyzer, token lexer.Token) string {
	if analyzer == nil || token.Lexeme != "spawn" {
		return ""
	}
	result, ok := analyzer.SpawnResultAt(token.File, token.Line, token.Column)
	if !ok {
		return ""
	}
	form := "call"
	origin := "declared by the spawned callable"
	if result.Block {
		form = "block"
		origin = "inferred from the block's explicit returns"
		if result.Result.Kind == sema.VoidType {
			origin = "the block has no value-bearing return; a final call is not an implicit return"
		}
	}
	lines := []string{
		"\n\n**spawn " + result.Kind + " " + form + "**",
		"",
		"- child result: `" + lspTypeName(result.Result) + "` (" + origin + ")",
		"- creation result: `" + lspTypeName(result.Raw) + "`",
		"- successful handle: `" + lspTypeName(result.Handle) + "`",
	}
	for _, fact := range analyzer.SpawnTransfers() {
		if fact.Source.File == token.File && fact.Source.Line == token.Line && fact.Source.Column == token.Column {
			lines = append(lines, "", "**Transfer provenance**", "", fact.Display())
		}
	}
	return strings.Join(lines, "\n")
}
