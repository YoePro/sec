package formatter

import (
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// fixForeignDeclarationForms corrects foreign declaration shapes whose Sec
// form is unique:
//
//   - a foreign return arrow `fn Name(...) -> Type` loses the arrow (§ 27(2));
//   - `let name Type = value` (also `let mut`) gains the colon, and its `=`
//     becomes `:=` (§ 27(3));
//   - `property Name Type {` gains the colon (§ 27(4));
//   - a function parameter `name Type` and a stored struct field
//     `name Type,` gain the colon (§ 27(5)).
//
// Each shape needs a proven declaration context (a function parameter list, a
// `type Name struct` body, a line-initial `let` or `property`), and the type
// must start with an identifier or `[`. Anything else is left unchanged.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting; the corrected source is accepted only if it parses.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(2)–(5) foreign declaration forms
func fixForeignDeclarationForms(text string) string {
	return runFormatPass(text, foreignDeclarationFormEdits)
}

// foreignDeclarationFormEdits computes the edits of fixForeignDeclarationForms against one shared snapshot.
func foreignDeclarationFormEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if hasUncertainConcreteSyntax(document) {
		return nil
	}
	elements := document.Elements
	closeOf := map[int]int{}
	for _, group := range document.Groups {
		closeOf[group.Open] = group.Close
	}
	typeStart := func(index int) bool {
		if index < 0 || index >= len(elements) || elements[index].Kind != cst.Token {
			return false
		}
		switch elements[index].Token.Type {
		case lexer.IDENT, lexer.LBRACKET:
			return true
		}
		return false
	}
	nextToken := func(index int) int {
		for i := index + 1; i < len(elements); i++ {
			if elements[i].Kind == cst.Token {
				return i
			}
			if elements[i].Kind != cst.Whitespace || strings.ContainsAny(elements[i].Text, "\n\r") {
				return -1
			}
		}
		return -1
	}
	insertColon := func(name int) formatterReplacement {
		return formatterReplacement{start: elements[name].Span.End, end: elements[name].Span.End, text: ":"}
	}
	replacements := []formatterReplacement{}
	for index, element := range elements {
		if element.Kind != cst.Token {
			continue
		}
		switch element.Token.Type {
		case lexer.LPAREN:
			// § 27(2): the return arrow after a parameter list.
			if !functionParameterList(document, index) {
				continue
			}
			if arrow := nextToken(closeOf[index]); arrow >= 0 && elements[arrow].Token.Type == lexer.CONSUME_ARROW && typeStart(nextToken(arrow)) {
				replacements = append(replacements, formatterReplacement{start: elements[closeOf[index]].Span.End, end: elements[arrow].Span.End, text: ""})
			}
		case lexer.LET:
			// § 27(3): `let [mut] name Type = value`.
			if !startsLine(document, index) {
				continue
			}
			name := nextToken(index)
			if name >= 0 && elements[name].Token.Type == lexer.MUT {
				name = nextToken(name)
			}
			if name < 0 || elements[name].Token.Type != lexer.IDENT || !typeStart(nextToken(name)) {
				continue
			}
			line := lineTokens(document, index)
			operator, depth := -1, 0
			for _, candidate := range line {
				if candidate <= name {
					continue
				}
				switch elements[candidate].Token.Type {
				case lexer.LPAREN, lexer.LBRACKET, lexer.LBRACE, lexer.LT:
					depth++
				case lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE, lexer.GT:
					depth--
				case lexer.SHIFT_RIGHT:
					depth -= 2
				case lexer.ASSIGN, lexer.DECLARE, lexer.COLON:
					if depth == 0 && operator < 0 {
						operator = candidate
					}
				}
			}
			if operator < 0 || elements[operator].Token.Type == lexer.COLON || operator == line[len(line)-1] {
				continue
			}
			replacements = append(replacements, insertColon(name))
			if elements[operator].Token.Type == lexer.ASSIGN {
				replacements = append(replacements, formatterReplacement{start: elements[operator].Span.Start, end: elements[operator].Span.End, text: ":="})
			}
		case lexer.PROPERTY:
			// § 27(4): `property Name Type {`.
			name := nextToken(index)
			if name < 0 || elements[name].Token.Type != lexer.IDENT || !typeStart(nextToken(name)) || !startsLine(document, index) {
				continue
			}
			line := lineTokens(document, index)
			if elements[line[len(line)-1]].Token.Type == lexer.LBRACE {
				replacements = append(replacements, insertColon(name))
			}
		case lexer.IDENT:
			// § 27(5): `name Type` as a parameter or stored field.
			if !typeStart(nextToken(index)) || text[element.Span.End:elements[nextToken(index)].Span.Start] != " " {
				continue
			}
			open := innermostGroup(document, index)
			if open < 0 {
				continue
			}
			before := previousToken(document, index)
			switch {
			case elements[open].Token.Type == lexer.LPAREN && functionParameterList(document, open):
				if before >= 0 && (elements[before].Token.Type == lexer.LPAREN || elements[before].Token.Type == lexer.COMMA) {
					replacements = append(replacements, insertColon(index))
				}
			case elements[open].Token.Type == lexer.LBRACE && structDeclarationBody(document, open) && startsLine(document, index):
				line := lineTokens(document, index)
				last := elements[line[len(line)-1]].Token.Type
				if len(line) >= 2 && (last == lexer.COMMA || last == lexer.IDENT || last == lexer.RBRACKET || last == lexer.GT) {
					replacements = append(replacements, insertColon(index))
				}
			}
		}
	}
	return replacements
}

// structDeclarationBody reports whether the brace group opening at open is
// the body of a `type Name struct` declaration.
func structDeclarationBody(document cst.Document, open int) bool {
	keyword := previousToken(document, open)
	if keyword < 0 || document.Elements[keyword].Token.Type != lexer.STRUCT {
		return false
	}
	name := previousToken(document, keyword)
	if name < 0 || document.Elements[name].Token.Type != lexer.IDENT {
		return false
	}
	typeKeyword := previousToken(document, name)
	return typeKeyword >= 0 && document.Elements[typeKeyword].Token.Type == lexer.TYPE
}
