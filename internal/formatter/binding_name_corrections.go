package formatter

import (
	"path"
	"strings"

	"sec/internal/ast"
	"sec/internal/cst"
	"sec/internal/lexer"
)

// innermostGroup returns the opening element index of the innermost delimiter
// group that strictly contains element index, or -1 at top level.
func innermostGroup(document cst.Document, index int) int {
	open := -1
	for _, group := range document.Groups {
		if group.Open < index && index < group.Close && group.Open > open {
			open = group.Open
		}
	}
	return open
}

// previousToken returns the index of the token element before index, skipping
// whitespace and comments, or -1.
func previousToken(document cst.Document, index int) int {
	for i := index - 1; i >= 0; i-- {
		if document.Elements[i].Kind == cst.Token {
			return i
		}
	}
	return -1
}

// fixForeignBindingKeywords rewrites a foreign local `var` declaration to
// `let mut` and a foreign local `const` declaration to `let`, together with
// a foreign `=` initializer to `:=`. The declaration starts its line inside a
// block, names one identifier, optionally carries a `: Type` annotation, and
// has an initializer; a declaration without an initializer, a foreign type
// placement without a colon (§ 27(3)), a module-level `const` and any other
// use of the identifiers `var` and `const` stay unchanged. A plain `let` is
// never made mutable (§ 27(8)).
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting; the corrected source is accepted only if it parses.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(6)–(8) foreign binding keywords
func fixForeignBindingKeywords(text string) string {
	return runFormatPass(text, foreignBindingKeywordEdits)
}

// foreignBindingKeywordEdits computes the edits of fixForeignBindingKeywords against one shared snapshot.
func foreignBindingKeywordEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if !strings.Contains(text, "var") && !strings.Contains(text, "const") || hasUncertainConcreteSyntax(document) {
		return nil
	}
	elements := document.Elements
	replacements := []formatterReplacement{}
	for index, element := range elements {
		if element.Kind != cst.Token || element.Token.Type != lexer.IDENT || element.Text != "var" && element.Text != "const" || !startsLine(document, index) {
			continue
		}
		if open := innermostGroup(document, index); open < 0 || elements[open].Token.Type != lexer.LBRACE {
			continue
		}
		line := lineTokens(document, index)
		if len(line) < 4 || elements[line[1]].Token.Type != lexer.IDENT || text[element.Span.End:elements[line[1]].Span.Start] != " " {
			continue
		}
		// The initializer operator: directly after the name, or after a
		// `: Type` annotation at the line's own nesting level.
		initializer := -1
		switch elements[line[2]].Token.Type {
		case lexer.ASSIGN, lexer.DECLARE:
			initializer = 2
		case lexer.COLON:
			depth := 0
			for position := 3; position < len(line) && initializer < 0; position++ {
				switch elements[line[position]].Token.Type {
				case lexer.LPAREN, lexer.LBRACKET, lexer.LBRACE:
					depth++
				case lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE:
					depth--
				case lexer.ASSIGN, lexer.DECLARE:
					if depth == 0 && position > 3 {
						initializer = position
					}
				}
			}
		}
		if initializer < 0 || initializer == len(line)-1 {
			continue
		}
		keyword := "let mut"
		if element.Text == "const" {
			keyword = "let"
		}
		replacements = append(replacements, formatterReplacement{start: element.Span.Start, end: element.Span.End, text: keyword})
		if operator := elements[line[initializer]]; operator.Token.Type == lexer.ASSIGN {
			replacements = append(replacements, formatterReplacement{start: operator.Span.Start, end: operator.Span.End, text: ":="})
		}
	}
	return replacements
}

// fixForeignQualifiedNames rewrites `::` to `.` between the components of a
// qualified name whose root is a name the source file itself declares or
// imports (a top-level type, enum or union declaration, an import alias, or
// the last segment of an import path), so the name is an otherwise valid Sec
// qualified name. Every `::` of the chain must be directly followed by an
// identifier. The C qualification `c::` (§ 27(13a)), an undeclared foreign
// root such as `std::` (§ 27(13)–(14)) and a turbofish `::<` are never
// rewritten; no foreign symbol mapping is applied.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting; the corrected source is accepted only if it parses.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(12)–(14), § 27(13a) foreign qualified names
func fixForeignQualifiedNames(text string) string {
	return runFormatPass(text, foreignQualifiedNameEdits)
}

// foreignQualifiedNameEdits computes the edits of fixForeignQualifiedNames against one shared snapshot.
func foreignQualifiedNameEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if !strings.Contains(text, "::") || hasUncertainConcreteSyntax(document) {
		return nil
	}
	roots := declaredQualifierRoots(document, parsed.Program)
	delete(roots, "c")
	elements := document.Elements
	replacements := []formatterReplacement{}
	for index, element := range elements {
		if element.Kind != cst.Token || element.Token.Type != lexer.IDENT || !roots[element.Text] {
			continue
		}
		if previous := previousToken(document, index); previous >= 0 {
			switch elements[previous].Token.Type {
			case lexer.DOUBLE_COLON, lexer.DOT:
				continue // not the root of its chain
			}
		}
		chain := []formatterReplacement{}
		valid := true
		for position := index; position+2 < len(elements); position += 2 {
			separator, next := elements[position+1], elements[position+2]
			if separator.Kind != cst.Token || separator.Token.Type != lexer.DOUBLE_COLON {
				break
			}
			if next.Kind != cst.Token || next.Token.Type != lexer.IDENT {
				valid = false // turbofish or another foreign form
				break
			}
			chain = append(chain, formatterReplacement{start: separator.Span.Start, end: separator.Span.End, text: "."})
		}
		if valid {
			replacements = append(replacements, chain...)
		}
	}
	return replacements
}

// declaredQualifierRoots collects the names this source file declares at top
// level as types (type, enum, union, struct) and the module bindings its
// imports introduce.
func declaredQualifierRoots(document cst.Document, program *ast.Program) map[string]bool {
	roots := map[string]bool{}
	elements := document.Elements
	for index, element := range elements {
		if element.Kind != cst.Token || innermostGroup(document, index) >= 0 {
			continue
		}
		switch element.Token.Type {
		case lexer.TYPE, lexer.ENUM, lexer.UNION, lexer.STRUCT:
			for next := index + 1; next < len(elements); next++ {
				if elements[next].Kind == cst.Token {
					if elements[next].Token.Type == lexer.IDENT {
						roots[elements[next].Text] = true
					}
					break
				}
			}
		}
	}
	if program != nil {
		for _, statement := range program.Statements {
			if imported, ok := statement.(*ast.ImportStatement); ok {
				if imported.Alias != "" {
					roots[imported.Alias] = true
				} else if imported.Path != "" {
					roots[path.Base(imported.Path)] = true
				}
			}
		}
	}
	return roots
}

// fixHistoricalConsumingParameter rewrites the historical Sec consuming
// parameter `name: <- Type` (or `name:<- Type`) to `->name: Type`. The
// parameter must begin a function declaration's parameter list or follow a
// comma in it. A parameter that only has a move-only type is never given `->`
// (§ 27(28)).
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting; the corrected source is accepted only if it parses.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(27)–(28) consuming parameters
func fixHistoricalConsumingParameter(text string) string {
	return runFormatPass(text, historicalConsumingParameterEdits)
}

// historicalConsumingParameterEdits computes the edits of fixHistoricalConsumingParameter against one shared snapshot.
func historicalConsumingParameterEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if !strings.Contains(text, "<-") || hasUncertainConcreteSyntax(document) {
		return nil
	}
	elements := document.Elements
	replacements := []formatterReplacement{}
	for index, element := range elements {
		if element.Kind != cst.Token || element.Token.Type != lexer.MOVE_ASSIGN && element.Token.Type != lexer.MOVE_DECLARE {
			continue
		}
		colon := index
		if element.Token.Type == lexer.MOVE_ASSIGN {
			colon = previousToken(document, index)
			if colon < 0 || elements[colon].Token.Type != lexer.COLON {
				continue
			}
		}
		name := previousToken(document, colon)
		if name < 0 || elements[name].Token.Type != lexer.IDENT || text[elements[name].Span.End:elements[colon].Span.Start] != "" {
			continue
		}
		before := previousToken(document, name)
		if before < 0 || elements[before].Token.Type != lexer.LPAREN && elements[before].Token.Type != lexer.COMMA {
			continue
		}
		open := innermostGroup(document, index)
		if open < 0 || elements[open].Token.Type != lexer.LPAREN || !functionParameterList(document, open) {
			continue
		}
		next := index + 1
		for next < len(elements) && elements[next].Kind == cst.Whitespace && !strings.ContainsAny(elements[next].Text, "\n\r") {
			next++
		}
		if next >= len(elements) || elements[next].Kind != cst.Token {
			continue
		}
		replacements = append(replacements,
			formatterReplacement{start: elements[name].Span.Start, end: elements[name].Span.Start, text: "->"},
			formatterReplacement{start: elements[colon].Span.Start, end: elements[next].Span.Start, text: ": "})
	}
	return replacements
}

// functionParameterList reports whether the parenthesis group opening at open
// is the parameter list of a function declaration: `fn Name(` or
// `fn Name[T](`.
func functionParameterList(document cst.Document, open int) bool {
	elements := document.Elements
	name := previousToken(document, open)
	if name >= 0 && elements[name].Token.Type == lexer.RBRACKET {
		for _, group := range document.Groups {
			if group.Close == name {
				name = previousToken(document, group.Open)
				break
			}
		}
	}
	if name < 0 || elements[name].Token.Type != lexer.IDENT {
		return false
	}
	keyword := previousToken(document, name)
	return keyword >= 0 && elements[keyword].Token.Type == lexer.FN
}

// fixForeignInequality rewrites the F#/SQL-style inequality `<>` to `!=` in a
// comparison: `<` and `>` are adjacent, a space separates them from both
// operands, the left operand ends with an identifier, literal or closing
// delimiter, and the right operand starts with one or with `(`, `-` or `!`.
// An empty generic argument list (`Make<>()`) has no space before `<` and is
// left unchanged.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting; the corrected source is accepted only if it parses.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(29) foreign inequality spelling
func fixForeignInequality(text string) string {
	return runFormatPass(text, foreignInequalityEdits)
}

// foreignInequalityEdits computes the edits of fixForeignInequality against one shared snapshot.
func foreignInequalityEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if !strings.Contains(text, "<>") || hasUncertainConcreteSyntax(document) {
		return nil
	}
	elements := document.Elements
	replacements := []formatterReplacement{}
	for index := 1; index+2 < len(elements); index++ {
		less, greater := elements[index], elements[index+1]
		if less.Kind != cst.Token || less.Token.Type != lexer.LT || greater.Kind != cst.Token || greater.Token.Type != lexer.GT {
			continue
		}
		if elements[index-1].Text != " " || elements[index+2].Text != " " {
			continue
		}
		left, right := previousToken(document, index), index+3
		if left < 0 || right >= len(elements) || elements[right].Kind != cst.Token {
			continue
		}
		if !operandEnd(elements[left].Token.Type) || !operandStart(elements[right].Token.Type) {
			continue
		}
		replacements = append(replacements, formatterReplacement{start: less.Span.Start, end: greater.Span.End, text: "!="})
	}
	return replacements
}

func operandEnd(kind lexer.TokenType) bool {
	switch kind {
	case lexer.IDENT, lexer.INT, lexer.FLOAT, lexer.STRING, lexer.CHAR, lexer.TRUE, lexer.FALSE, lexer.RPAREN, lexer.RBRACKET:
		return true
	}
	return false
}

func operandStart(kind lexer.TokenType) bool {
	switch kind {
	case lexer.IDENT, lexer.INT, lexer.FLOAT, lexer.STRING, lexer.CHAR, lexer.TRUE, lexer.FALSE, lexer.LPAREN, lexer.MINUS, lexer.NOT:
		return true
	}
	return false
}
