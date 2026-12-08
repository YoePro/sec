package main

import (
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// lifetimeHover presents the lifetime of the reference holder declared at
// the cursor: its origin and storage, the call whose returned-reference
// summary produced it, the Arena incarnation it depends on and the later
// Reset/Release operations that invalidate it, and the resolved end of the
// borrow the holder retains. It reads ResolvedLifetimeAt only; there is no
// second LSP lifetime engine, and no edit is offered.
// Rules: rules/memory/lifetime_analysis.md — §§ 2, 6, 12; rules/memory/arena.md — § 44;
// rules/tooling/lsp.md — "Hover".
func lifetimeHover(analyzer *sema.Analyzer, token lexer.Token) string {
	if analyzer == nil {
		return ""
	}
	fact, ok := analyzer.ResolvedLifetimeAt(token.File, token.Line, token.Column)
	if !ok {
		return ""
	}
	return "\n\n**Lifetime**\n\n" + strings.Join(fact.DisplayLines(), "\n")
}
