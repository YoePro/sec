package main

import (
	"fmt"
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// documentHighlightText is the LSP kind of a highlight that is neither a
// read nor a write, such as a control-flow target.
const documentHighlightText = 1

// blockExpressionHover explains the local boundary of a block expression at
// the cursor. On a `return` that completes a block it names the block it
// completes, its result type and where control continues, and states that the
// return does not leave the enclosing function. On the block's braces or
// unsafe marker it lists the explicit returns that supply the result. It reads
// Sema's BlockExpressionAt only.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(4)
//   - rules/tooling/lsp.md — "Hover", "Amendment block expressions"
func blockExpressionHover(analyzer *sema.Analyzer, token lexer.Token) string {
	if analyzer == nil {
		return ""
	}
	block, ok := analyzer.BlockExpressionAt(token.File, token.Line, token.Column)
	if !ok {
		return ""
	}
	result := "an unresolved result"
	if block.Resolved {
		result = "result `" + sema.TypeDisplayName(block.ResultType) + "`"
	}
	kind := "block expression"
	if block.Unsafe.Line != 0 {
		kind = "unsafe block expression"
	}
	if token.Type == lexer.RETURN {
		return fmt.Sprintf("\n\nThis `return` completes the %s opened at line %d with %s; control continues after its closing brace at line %d. It does not return from the enclosing function.",
			kind, block.Open.Line, result, block.Close.Line)
	}
	lines := make([]string, 0, len(block.Returns))
	for _, ret := range block.Returns {
		lines = append(lines, fmt.Sprint(ret.Line))
	}
	returns := "no explicit return"
	if len(lines) > 0 {
		returns = "explicit returns at line " + strings.Join(lines, ", ")
	}
	return fmt.Sprintf("\n\n%s with %s, supplied by %s. A final expression is not an implicit return.",
		strings.ToUpper(kind[:1])+kind[1:], result, returns)
}

// blockExpressionHighlights highlights the local return target: on a block
// expression's brace, unsafe marker or one of its completing returns, the
// braces and every return that completes that block.
//
// Rules:
//   - rules/tooling/lsp.md — "Amendment block expressions"
func blockExpressionHighlights(analyzer *sema.Analyzer, text string, token lexer.Token) ([]documentHighlight, bool) {
	if analyzer == nil {
		return nil, false
	}
	block, ok := analyzer.BlockExpressionAt(token.File, token.Line, token.Column)
	if !ok {
		return nil, false
	}
	tokens := []lexer.Token{block.Open}
	if block.Unsafe.Line != 0 {
		tokens = append([]lexer.Token{block.Unsafe}, tokens...)
	}
	tokens = append(tokens, block.Returns...)
	tokens = append(tokens, block.Close)
	highlights := make([]documentHighlight, 0, len(tokens))
	for _, target := range tokens {
		highlights = append(highlights, documentHighlight{Range: tokenRange(text, target), Kind: documentHighlightText})
	}
	return highlights, true
}
