package formatter

import (
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// typeToken is one token of a type run; `>>` is split into two `>`.
type typeToken struct {
	kind lexer.TokenType
	text string
}

// fixForeignTypeSyntax corrects foreign type spellings in proven type
// positions and the Rust turbofish:
//
//   - Go-style prefix slices `[]byte` and `[][]byte` become `byte[]` and
//     `byte[][]` (§ 27(9));
//   - angle-bracket generic arguments `Result<string, Error>` become
//     `Result[string, Error]` (§ 27(10)), while a possible quantity type such as
//     `int<rpm>` stays;
//   - `Parser::Parse::<Token>(input)` becomes `Parser.Parse[Token](input)`
//     (§ 27(11)).
//
// A proven type position is the type after the colon of a function
// parameter, a `type Name struct` field, a line-initial `let` or `property`,
// or the return type after a function parameter list. The whole type must
// match the small type grammar `[]* Name(.Name)* [<Type, ...>] ([]|[N])*`;
// anything else, a generic call such as `Make<int>(1)` (whose `<` is not
// provably a generic delimiter) and the canonical `c::` stay unchanged.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting; the corrected source is accepted only if it parses.
//
// Rules:
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
//   - rules/tooling/formatter.md — § 27(9)–(11) foreign type syntax
func fixForeignTypeSyntax(text string) string {
	return runFormatPass(text, foreignTypeSyntaxEdits)
}

// foreignTypeSyntaxEdits computes the edits of fixForeignTypeSyntax against one shared snapshot.
func foreignTypeSyntaxEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if !strings.ContainsAny(text, "<[") || hasUncertainConcreteSyntax(document) {
		return nil
	}
	elements := document.Elements
	closeOf := map[int]int{}
	for _, group := range document.Groups {
		closeOf[group.Open] = group.Close
	}
	replacements := []formatterReplacement{}
	for index, element := range elements {
		if element.Kind != cst.Token {
			continue
		}
		start := -1
		switch element.Token.Type {
		case lexer.COLON:
			if typeAnnotationColon(document, index) {
				start = index
			}
		case lexer.LPAREN:
			if functionParameterList(document, index) {
				start = closeOf[index]
			}
		case lexer.IDENT:
			if edit, ok := turbofishEdit(document, index); ok {
				replacements = append(replacements, edit)
			}
		}
		if start < 0 {
			continue
		}
		run := typeRun(document, start)
		if len(run) == 0 {
			continue
		}
		tokens := []typeToken{}
		foreign := false
		for _, position := range run {
			token := elements[position]
			switch token.Token.Type {
			case lexer.SHIFT_RIGHT:
				tokens = append(tokens, typeToken{lexer.GT, ">"}, typeToken{lexer.GT, ">"})
				foreign = true
			case lexer.LT, lexer.GT:
				foreign = true
				tokens = append(tokens, typeToken{token.Token.Type, token.Text})
			default:
				tokens = append(tokens, typeToken{token.Token.Type, token.Text})
			}
		}
		if len(tokens) > 1 && tokens[0].kind == lexer.LBRACKET && tokens[1].kind == lexer.RBRACKET {
			foreign = true
		}
		if !foreign {
			continue
		}
		rewritten, next, ok := parseForeignType(tokens, 0)
		if !ok || next != len(tokens) {
			continue
		}
		first, last := elements[run[0]], elements[run[len(run)-1]]
		if rewritten == text[first.Span.Start:last.Span.End] {
			continue
		}
		replacements = append(replacements, formatterReplacement{start: first.Span.Start, end: last.Span.End, text: rewritten})
	}
	return replacements
}

// typeAnnotationColon reports whether the colon at index introduces the type
// of a function parameter, a struct field, or a line-initial `let` or
// `property` declaration.
func typeAnnotationColon(document cst.Document, index int) bool {
	elements := document.Elements
	name := previousToken(document, index)
	if name < 0 || elements[name].Token.Type != lexer.IDENT {
		return false
	}
	if open := innermostGroup(document, index); open >= 0 {
		switch elements[open].Token.Type {
		case lexer.LPAREN:
			if functionParameterList(document, open) {
				return true
			}
		case lexer.LBRACE:
			if structDeclarationBody(document, open) {
				return true
			}
		}
	}
	first := index
	for !startsLine(document, first) {
		previous := previousToken(document, first)
		if previous < 0 {
			break
		}
		first = previous
	}
	switch elements[first].Token.Type {
	case lexer.LET, lexer.PROPERTY:
		return true
	}
	return false
}

// typeRun returns the token indexes of the type that follows element after:
// it ends before a `,`, `)`, `=`, `:=` or `{` outside its own brackets and at
// the end of the line.
func typeRun(document cst.Document, after int) []int {
	elements := document.Elements
	run := []int{}
	depth := 0
	for i := after + 1; i < len(elements); i++ {
		element := elements[i]
		if element.Kind == cst.Whitespace {
			if strings.ContainsAny(element.Text, "\n\r") {
				break
			}
			continue
		}
		if element.Kind != cst.Token {
			break
		}
		kind := element.Token.Type
		if depth == 0 {
			switch kind {
			case lexer.COMMA, lexer.RPAREN, lexer.ASSIGN, lexer.DECLARE, lexer.LBRACE, lexer.RBRACE:
				return run
			}
		}
		switch kind {
		case lexer.LT, lexer.LBRACKET:
			depth++
		case lexer.GT, lexer.RBRACKET:
			depth--
		case lexer.SHIFT_RIGHT:
			depth -= 2
		}
		if depth < 0 {
			return nil
		}
		run = append(run, i)
	}
	return run
}

// parseForeignType parses `[]* Name(.Name)* [<Type, ...>|[Type, ...]] ([]|[N])*`
// from tokens[at] and returns its canonical Sec spelling.
func parseForeignType(tokens []typeToken, at int) (string, int, bool) {
	prefixes := 0
	for at+1 < len(tokens) && tokens[at].kind == lexer.LBRACKET && tokens[at+1].kind == lexer.RBRACKET {
		prefixes++
		at += 2
	}
	if at >= len(tokens) || tokens[at].kind != lexer.IDENT {
		return "", at, false
	}
	var out strings.Builder
	out.WriteString(tokens[at].text)
	at++
	for at+1 < len(tokens) && tokens[at].kind == lexer.DOT && tokens[at+1].kind == lexer.IDENT {
		out.WriteString("." + tokens[at+1].text)
		at += 2
	}
	if at < len(tokens) && (tokens[at].kind == lexer.LT || tokens[at].kind == lexer.LBRACKET && at+1 < len(tokens) && tokens[at+1].kind != lexer.RBRACKET && tokens[at+1].kind != lexer.INT) {
		closing := lexer.GT
		if tokens[at].kind == lexer.LBRACKET {
			closing = lexer.RBRACKET
		}
		if closing == lexer.GT && at+2 < len(tokens) && tokens[at+1].kind == lexer.IDENT && tokens[at+2].kind == lexer.GT &&
			mayBeUnitAnnotation(out.String(), tokens[at+1].text) {
			out.WriteString("<" + tokens[at+1].text + ">")
			at += 3
		} else {
			arguments, next, ok := parseForeignTypeList(tokens, at+1, closing)
			if !ok {
				return "", at, false
			}
			out.WriteString("[" + arguments + "]")
			at = next
		}
	}
	for at+1 < len(tokens) && tokens[at].kind == lexer.LBRACKET {
		switch {
		case tokens[at+1].kind == lexer.RBRACKET:
			out.WriteString("[]")
			at += 2
		case at+2 < len(tokens) && tokens[at+1].kind == lexer.INT && tokens[at+2].kind == lexer.RBRACKET:
			out.WriteString("[" + tokens[at+1].text + "]")
			at += 3
		default:
			return "", at, false
		}
	}
	out.WriteString(strings.Repeat("[]", prefixes))
	return out.String(), at, true
}

// mayBeUnitAnnotation reports whether `base<name>` can be a quantity type such
// as `int<rpm>` or `Level<rpm>`, which is canonical Sec. Only a built-in
// generic owner or a built-in type argument proves a foreign generic list.
// Rules: rules/tooling/formatter.md — § 27(10); rules/types/units.md — § 14.
func mayBeUnitAnnotation(base string, name string) bool {
	switch base {
	case "Result", "Option", "list", "map", "set", "List", "Map", "Set", "Channel":
		return false
	}
	if builtinNumericNames[base] {
		return true
	}
	switch name {
	case "string", "bool", "char", "rune":
		return false
	}
	return !builtinNumericNames[name]
}

// builtinNumericNames are the built-in carriers of a quantity.
// Rules: rules/types/units.md — § 14.
var builtinNumericNames = map[string]bool{
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "byte": true,
	"float": true, "float32": true, "float64": true,
	"decimal": true, "decimal32": true, "decimal64": true, "decimal128": true,
}

// parseForeignTypeList parses `Type, ...` up to and including closing.
func parseForeignTypeList(tokens []typeToken, at int, closing lexer.TokenType) (string, int, bool) {
	arguments := []string{}
	for {
		argument, next, ok := parseForeignType(tokens, at)
		if !ok {
			return "", at, false
		}
		arguments = append(arguments, argument)
		at = next
		if at >= len(tokens) {
			return "", at, false
		}
		switch tokens[at].kind {
		case lexer.COMMA:
			at++
		case closing:
			return strings.Join(arguments, ", "), at + 1, true
		default:
			return "", at, false
		}
	}
}

// turbofishEdit rewrites a turbofish chain rooted at element index:
// `A::B::<T, U>(` becomes `A.B[T, U](`. The root must not be the C
// qualifier `c`.
func turbofishEdit(document cst.Document, index int) (formatterReplacement, bool) {
	elements := document.Elements
	if elements[index].Text == "c" {
		return formatterReplacement{}, false
	}
	if previous := previousToken(document, index); previous >= 0 {
		switch elements[previous].Token.Type {
		case lexer.DOUBLE_COLON, lexer.DOT:
			return formatterReplacement{}, false
		}
	}
	var out strings.Builder
	out.WriteString(elements[index].Text)
	position := index + 1
	for position+1 < len(elements) && elements[position].Kind == cst.Token && elements[position].Token.Type == lexer.DOUBLE_COLON &&
		elements[position+1].Kind == cst.Token && elements[position+1].Token.Type == lexer.IDENT {
		out.WriteString("." + elements[position+1].Text)
		position += 2
	}
	if position+1 >= len(elements) || elements[position].Token.Type != lexer.DOUBLE_COLON || elements[position+1].Token.Type != lexer.LT {
		return formatterReplacement{}, false
	}
	tokens := []typeToken{}
	end := -1
	depth := 0
	for i := position + 2; i < len(elements) && end < 0; i++ {
		element := elements[i]
		if element.Kind == cst.Whitespace {
			continue
		}
		if element.Kind != cst.Token {
			return formatterReplacement{}, false
		}
		switch element.Token.Type {
		case lexer.LT:
			depth++
			tokens = append(tokens, typeToken{lexer.LT, "<"})
		case lexer.GT:
			if depth == 0 {
				end = i
				continue
			}
			depth--
			tokens = append(tokens, typeToken{lexer.GT, ">"})
		case lexer.SHIFT_RIGHT:
			// `>>` closes a nested argument and the turbofish itself.
			if depth != 1 {
				return formatterReplacement{}, false
			}
			depth--
			tokens = append(tokens, typeToken{lexer.GT, ">"})
			end = i
		default:
			tokens = append(tokens, typeToken{element.Token.Type, element.Text})
		}
	}
	if end < 0 || end+1 >= len(elements) || elements[end+1].Kind != cst.Token || elements[end+1].Token.Type != lexer.LPAREN {
		return formatterReplacement{}, false
	}
	arguments, next, ok := parseForeignTypeList(append(tokens, typeToken{lexer.GT, ">"}), 0, lexer.GT)
	if !ok || next != len(tokens)+1 {
		return formatterReplacement{}, false
	}
	return formatterReplacement{start: elements[index].Span.Start, end: elements[end].Span.End, text: out.String() + "[" + arguments + "]"}, true
}
