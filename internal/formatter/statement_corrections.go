package formatter

import (
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// fixTrailingStatementSemicolons removes a foreign `;` that only terminates a
// statement: it is the last token of its physical line (only whitespace or a
// line comment may follow), the token before it is on the same line and
// completes a statement, it is not inside a parenthesis or bracket group, and
// it is the only `;` of its line. A semicolon-separated multi-statement line
// (`A(); B()`), a C-style loop header and an empty statement are left
// unchanged, because their transformation is not a trivial terminator removal.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting; the corrected source is accepted only if it parses.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(20)–(21) foreign statement semicolons
func fixTrailingStatementSemicolons(text string) string {
	return runFormatPass(text, trailingStatementSemicolonEdits)
}

// trailingStatementSemicolonEdits computes the edits of
// fixTrailingStatementSemicolons against one shared snapshot.
func trailingStatementSemicolonEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if !strings.Contains(text, ";") || hasUncertainConcreteSyntax(document) {
		return nil
	}
	elements := document.Elements
	nested := func(index int) bool {
		for _, group := range document.Groups {
			if group.Open < index && index < group.Close {
				switch elements[group.Open].Token.Type {
				case lexer.LPAREN, lexer.LBRACKET:
					return true
				}
			}
		}
		return false
	}
	replacements := []formatterReplacement{}
	for index, element := range elements {
		if element.Kind != cst.Token || element.Token.Type != lexer.SEMICOLON || startsLine(document, index) || nested(index) {
			continue
		}
		previous := -1
		for i := index - 1; i >= 0 && previous < 0; i-- {
			switch elements[i].Kind {
			case cst.Token:
				previous = i
			case cst.Whitespace:
			default:
				i = -1
			}
		}
		if previous < 0 {
			continue
		}
		switch elements[previous].Token.Type {
		case lexer.LBRACE, lexer.SEMICOLON, lexer.COMMA, lexer.COLON:
			continue
		}
		// The rest of the line holds only horizontal whitespace and at most a
		// line comment.
		lastOnLine := true
		for i := index + 1; i < len(elements); i++ {
			next := elements[i]
			if next.Kind == cst.Whitespace {
				if strings.ContainsAny(next.Text, "\n\r") {
					break
				}
				continue
			}
			if next.Kind == cst.Comment && strings.HasPrefix(next.Text, "//") {
				continue
			}
			lastOnLine = false
			break
		}
		if !lastOnLine || semicolonsOnLine(elements, index) != 1 {
			continue
		}
		start := element.Span.Start
		for start > elements[previous].Span.End && isHorizontalFormatterByte(text[start-1]) {
			start--
		}
		replacements = append(replacements, formatterReplacement{start: start, end: element.Span.End, text: ""})
	}
	return replacements
}

// semicolonsOnLine counts the `;` tokens on the physical line of element
// index; any element spanning a line break ends the line.
func semicolonsOnLine(elements []cst.Element, index int) int {
	count := 0
	for _, step := range []int{-1, 1} {
		for i := index + step; i >= 0 && i < len(elements); i += step {
			if strings.ContainsAny(elements[i].Text, "\n\r") {
				break
			}
			if elements[i].Kind == cst.Token && elements[i].Token.Type == lexer.SEMICOLON {
				count++
			}
		}
	}
	return count + 1
}
