package main

import (
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// arenaHover presents the Arena at the cursor (its declaration or the receiver
// of an Arena operation): domain, how and where the domain was created,
// backing and provider, capacity, the represented epoch at this point and the
// allocation profile. It reads ResolvedArenaAt only; a domain whose creation
// is not visible here (an Arena parameter) is shown as caller-provided rather
// than given an invented backing.
// Rules: rules/memory/arena.md — §§ 4.2, 10–12, 44, 77; rules/tooling/lsp.md — "Hover".
func arenaHover(analyzer *sema.Analyzer, token lexer.Token) string {
	if analyzer == nil {
		return ""
	}
	fact, ok := analyzer.ResolvedArenaAt(token.File, token.Line, token.Column)
	if !ok {
		return ""
	}
	return "\n\n**Arena**\n\n" + strings.Join(fact.DisplayLines(), "\n")
}
