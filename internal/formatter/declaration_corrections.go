package formatter

import (
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// lineTokens returns the indexes of the CST token elements on the physical
// line that starts at element first, and whether first begins its line: only
// whitespace without a line break may separate the tokens, so a comment, an
// error element or a line break ends the run.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), § 26(4).
func lineTokens(document cst.Document, first int) []int {
	indexes := []int{}
	for i := first; i < len(document.Elements); i++ {
		element := document.Elements[i]
		switch element.Kind {
		case cst.Token:
			indexes = append(indexes, i)
		case cst.Whitespace:
			if strings.ContainsAny(element.Text, "\n\r") {
				return indexes
			}
		default:
			return indexes
		}
	}
	return indexes
}

// startsLine reports whether element index is the first element of its
// physical line (after optional indentation).
// Rules: rules/tooling/formatter.md — § 5(1).
func startsLine(document cst.Document, index int) bool {
	for i := index - 1; i >= 0; i-- {
		element := document.Elements[i]
		switch element.Kind {
		case cst.Whitespace:
			if strings.ContainsAny(element.Text, "\n\r") {
				return true
			}
		case cst.BOM:
			return true
		default:
			return false
		}
	}
	return true
}

// fixForeignFunctionKeyword rewrites a foreign `func` declaration keyword to
// `fn`. It applies only to a line that starts with the identifier `func`,
// followed by one identifier and the opening parenthesis of a delimiter group
// that closes on the same line, with an opening brace on that line after the
// parameter list. Any other use of the identifier `func` (a binding, a call, a
// declaration without a body) is left unchanged.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(1) foreign function keywords
func fixForeignFunctionKeyword(text string) string {
	return runFormatPass(text, foreignFunctionKeywordEdits)
}

// foreignFunctionKeywordEdits computes the edits of fixForeignFunctionKeyword against one shared snapshot.
func foreignFunctionKeywordEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if !strings.Contains(text, "func") || hasUncertainConcreteSyntax(document) {
		return nil
	}
	closeOf := map[int]int{}
	for _, group := range document.Groups {
		closeOf[group.Open] = group.Close
	}
	replacements := []formatterReplacement{}
	for index, element := range document.Elements {
		if element.Kind != cst.Token || element.Token.Type != lexer.IDENT || element.Text != "func" || !startsLine(document, index) {
			continue
		}
		line := lineTokens(document, index)
		if len(line) < 4 || document.Elements[line[1]].Token.Type != lexer.IDENT || document.Elements[line[2]].Token.Type != lexer.LPAREN {
			continue
		}
		if gap := text[element.Span.End:document.Elements[line[1]].Span.Start]; !strings.HasPrefix(gap, " ") {
			continue
		}
		close, ok := closeOf[line[2]]
		if !ok || close < 0 {
			continue
		}
		body := false
		for _, candidate := range line[3:] {
			if candidate > close && document.Elements[candidate].Token.Type == lexer.LBRACE {
				body = true
				break
			}
		}
		if body {
			replacements = append(replacements, formatterReplacement{start: element.Span.Start, end: element.Span.End, text: "fn"})
		}
	}
	return replacements
}

// fixReversedTypeDeclarationOrder rewrites the reversed declaration headers
// `type struct Name`, `type union Name` and `type register Name[...]` to the
// canonical `type Name struct`, `type Name union` and `type Name
// register[...]`. The header must start its line with single spaces between
// its tokens; the name of a struct or union must be followed by whitespace, an
// opening brace or the end of the source, and a register name directly by its
// width bracket. A contextual `register` without that shape is left alone.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27 reversed type declaration order
func fixReversedTypeDeclarationOrder(text string) string {
	return runFormatPass(text, reversedTypeDeclarationEdits)
}

// reversedTypeDeclarationEdits computes the edits of fixReversedTypeDeclarationOrder against one shared snapshot.
func reversedTypeDeclarationEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if !strings.Contains(text, "type ") || hasUncertainConcreteSyntax(document) {
		return nil
	}
	replacements := []formatterReplacement{}
	elements := document.Elements
	for index, element := range elements {
		if element.Kind != cst.Token || element.Token.Type != lexer.TYPE || !startsLine(document, index) {
			continue
		}
		if index+4 >= len(elements) || elements[index+1].Text != " " || elements[index+3].Text != " " {
			continue
		}
		kind, name := elements[index+2], elements[index+4]
		if kind.Kind != cst.Token || name.Kind != cst.Token || name.Token.Type != lexer.IDENT {
			continue
		}
		var after *cst.Element
		if index+5 < len(elements) {
			after = &elements[index+5]
		}
		switch {
		case kind.Token.Type == lexer.STRUCT || kind.Token.Type == lexer.UNION:
			if after != nil && after.Kind != cst.Whitespace && (after.Kind != cst.Token || after.Token.Type != lexer.LBRACE) {
				continue
			}
		case kind.Token.Type == lexer.IDENT && kind.Text == "register":
			if after == nil || after.Kind != cst.Token || after.Token.Type != lexer.LBRACKET {
				continue
			}
		default:
			continue
		}
		replacements = append(replacements, formatterReplacement{start: kind.Span.Start, end: name.Span.End, text: name.Text + " " + kind.Text})
	}
	return replacements
}

// applyFormatterReplacements applies disjoint replacements from right to left
// so earlier byte spans stay valid.
// Rules: rules/tooling/formatter.md — § 29(1).
func applyFormatterReplacements(text string, replacements []formatterReplacement) string {
	for i := len(replacements) - 1; i >= 0; i-- {
		replacement := replacements[i]
		text = text[:replacement.start] + replacement.text + text[replacement.end:]
	}
	return text
}

// fixForeignAggregateKeyword rewrites a foreign aggregate declaration header
// `struct Name {` (planned Sec 0.2 syntax, grammar.md § 20) or `union Name {`
// to the canonical Sec 0.1 `type Name struct {` or `type Name union {`. A
// standalone `enum Name {` is valid Sec (grammar.md § 22) and is not touched. The header
// must start its line outside every delimiter group, with one space between
// the keyword and the name and the opening brace of the body directly after
// the name on the same line; a generic, attributed or otherwise decorated
// header is not uniquely determined and stays unchanged. The body is not
// translated; the corrected source is accepted only if it parses.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(30)–(31) foreign aggregate keywords
func fixForeignAggregateKeyword(text string) string {
	return runFormatPass(text, foreignAggregateKeywordEdits)
}

// foreignAggregateKeywordEdits computes the edits of fixForeignAggregateKeyword against one shared snapshot.
func foreignAggregateKeywordEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if hasUncertainConcreteSyntax(document) {
		return nil
	}
	replacements := []formatterReplacement{}
	elements := document.Elements
	for index, element := range elements {
		if element.Kind != cst.Token || !startsLine(document, index) {
			continue
		}
		switch element.Token.Type {
		case lexer.STRUCT, lexer.UNION:
		default:
			continue
		}
		nested := false
		for _, group := range document.Groups {
			if group.Open < index && index < group.Close {
				nested = true
				break
			}
		}
		line := lineTokens(document, index)
		if nested || len(line) < 3 || elements[line[1]].Token.Type != lexer.IDENT || elements[line[2]].Token.Type != lexer.LBRACE {
			continue
		}
		name := elements[line[1]]
		if text[element.Span.End:name.Span.Start] != " " {
			continue
		}
		replacements = append(replacements, formatterReplacement{start: element.Span.Start, end: name.Span.End, text: "type " + name.Text + " " + element.Text})
	}
	return replacements
}
