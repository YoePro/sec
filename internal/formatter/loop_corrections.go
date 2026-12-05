package formatter

import (
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// fixForeignLoopForms rewrites foreign loop headers whose Sec form is
// uniquely determined. Each header starts its line, and its last token on the
// line is the opening brace of the loop body:
//
//   - the C-style infinite loop `for (;;) {` becomes `for {`;
//   - the Rust-style infinite loop `loop {` becomes `for {`;
//   - the Go-style condition loop `for condition {` becomes
//     `while condition {` when the header holds one expression: no `in`, no
//     `,`, no `;`, no `:=` and no `=` outside nested groups, so an iterable
//     `for`, a Go `range` clause and a C-style three-clause loop are left
//     unchanged (§ 27(25)).
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting; the corrected source is accepted only if it parses.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(22)–(25) foreign loop forms
//   - rules/foundations/grammar.md — §§ 50, 51(6)–(7), 52
func fixForeignLoopForms(text string) string {
	return runFormatPass(text, foreignLoopFormEdits)
}

// foreignLoopFormEdits computes the edits of fixForeignLoopForms against one shared snapshot.
func foreignLoopFormEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if hasUncertainConcreteSyntax(document) {
		return nil
	}
	elements := document.Elements
	closeOf := map[int]int{}
	for _, group := range document.Groups {
		closeOf[group.Open] = group.Close
	}
	replacements := []formatterReplacement{}
	for index, element := range elements {
		if element.Kind != cst.Token || !startsLine(document, index) {
			continue
		}
		line := lineTokens(document, index)
		last := line[len(line)-1]
		if len(line) < 2 || elements[last].Token.Type != lexer.LBRACE {
			continue
		}
		header := line[1 : len(line)-1]
		switch {
		case element.Token.Type == lexer.IDENT && element.Text == "loop" && len(header) == 0:
			replacements = append(replacements, formatterReplacement{start: element.Span.Start, end: element.Span.End, text: "for"})
		case element.Token.Type == lexer.FOR && cStyleInfiniteHeader(elements, header):
			replacements = append(replacements, formatterReplacement{start: element.Span.Start, end: elements[last].Span.Start, text: "for "})
		case element.Token.Type == lexer.FOR && len(header) > 0 && conditionOnlyHeader(elements, header, closeOf):
			replacements = append(replacements, formatterReplacement{start: element.Span.Start, end: element.Span.End, text: "while"})
		}
	}
	return replacements
}

// cStyleInfiniteHeader reports whether header is exactly `(;;)`.
func cStyleInfiniteHeader(elements []cst.Element, header []int) bool {
	want := []lexer.TokenType{lexer.LPAREN, lexer.SEMICOLON, lexer.SEMICOLON, lexer.RPAREN}
	if len(header) != len(want) {
		return false
	}
	for i, index := range header {
		if elements[index].Token.Type != want[i] {
			return false
		}
	}
	return true
}

// conditionOnlyHeader reports whether header is one expression: none of
// `in`, `,`, `;`, `:=` or `=` appears outside nested groups, and no `;`
// appears anywhere.
func conditionOnlyHeader(elements []cst.Element, header []int, closeOf map[int]int) bool {
	for i := 0; i < len(header); i++ {
		switch elements[header[i]].Token.Type {
		case lexer.IN, lexer.COMMA, lexer.SEMICOLON, lexer.DECLARE, lexer.ASSIGN:
			return false
		}
		if close, ok := closeOf[header[i]]; ok {
			for i+1 < len(header) && header[i+1] <= close {
				i++
				if elements[header[i]].Token.Type == lexer.SEMICOLON {
					return false
				}
			}
		}
	}
	return true
}

// fixForeignExpressionDefer rewrites the foreign expression form `defer
// Call(...)` to the Sec block-only `defer { Call(...) }`. The deferred
// operation must be the rest of the line and end with the closing parenthesis
// of a call whose arguments close on that line; a trailing comment, a brace on
// the line or any other operation shape leaves the line unchanged.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting; the corrected source is accepted only if it parses.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(26) foreign expression defer
//   - rules/foundations/grammar.md — DeferStatement
func fixForeignExpressionDefer(text string) string {
	return runFormatPass(text, foreignExpressionDeferEdits)
}

// foreignExpressionDeferEdits computes the edits of fixForeignExpressionDefer against one shared snapshot.
func foreignExpressionDeferEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if !strings.Contains(text, "defer") || hasUncertainConcreteSyntax(document) {
		return nil
	}
	elements := document.Elements
	openOf := map[int]int{}
	for _, group := range document.Groups {
		openOf[group.Close] = group.Open
	}
	replacements := []formatterReplacement{}
	for index, element := range elements {
		if element.Kind != cst.Token || element.Token.Type != lexer.DEFER || !startsLine(document, index) {
			continue
		}
		line := lineTokens(document, index)
		if len(line) < 4 {
			continue
		}
		last := line[len(line)-1]
		lineEnd := len(elements)
		if last+1 < len(elements) {
			lineEnd = last + 1
		}
		if lineEnd < len(elements) && (elements[lineEnd].Kind != cst.Whitespace || !strings.ContainsAny(elements[lineEnd].Text, "\n\r")) {
			continue // a comment or another element follows on the line
		}
		open, ok := openOf[last]
		if !ok || elements[last].Token.Type != lexer.RPAREN || open <= line[1] {
			continue
		}
		simple := true
		for _, candidate := range line[1:] {
			switch elements[candidate].Token.Type {
			case lexer.LBRACE, lexer.RBRACE, lexer.SEMICOLON:
				simple = false
			}
		}
		if !simple {
			continue
		}
		lineStart := strings.LastIndexAny(text[:element.Span.Start], "\n\r") + 1
		indentation := text[lineStart:element.Span.Start]
		operation := text[elements[line[1]].Span.Start:elements[last].Span.End]
		replacements = append(replacements, formatterReplacement{
			start: element.Span.Start,
			end:   elements[last].Span.End,
			text:  "defer {\n" + indentation + "    " + operation + "\n" + indentation + "}",
		})
	}
	return replacements
}
