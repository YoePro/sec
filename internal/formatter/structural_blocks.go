package formatter

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/cst"
	"sec/internal/lexer"
)

// formatStructuralBlockLayout makes every non-empty single-line structural
// declaration block multiline: struct, enum, union, register, interface, and
// impl blocks. Comma-separated blocks (struct fields, enum values, union
// variants) place each item on its own line with the multiline trailing
// comma; comma-free blocks (interface, impl, register) move their content off
// the brace lines, and later passes expand executable member bodies. Empty
// blocks stay compact, and blocks holding comments or several comma-free
// members on one line are left for structural formatting. Only line breaks
// and the trailing comma are inserted; indentation is owned by later passes.
// A body brace on a line of its own moves up to the declaration header.
//
// Rules:
//   - rules/tooling/formatter.md — § 15(1) structural declaration blocks, § 8(1) brace placement, § 8(7) empty blocks, § 11(2)–(3)
func formatStructuralBlockLayout(text string) string {
	if !strings.Contains(text, "{") {
		return text
	}
	return runLayoutPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		return structuralBlockEdits(text, parsed)
	})
}

// structuralBlockEdits computes the edits of formatStructuralBlockLayout against one shared snapshot.
func structuralBlockEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document, program := parsed.Document, parsed.Program
	if hasUncertainConcreteSyntax(document) || parsed.Parse.HasErrors || program == nil {
		return nil
	}
	byOffset := document.ASTIndexes()
	closeOf := map[int]int{}
	for _, group := range document.Groups {
		if group.Close >= 0 {
			closeOf[group.Open] = group.Close
		}
	}
	replacements := []formatterReplacement{}
	expand := func(token lexer.Token, commaSeparated bool) {
		start, ok := byOffset[token.ByteStart]
		if !ok {
			return
		}
		open := structuralBlockOpen(document, start)
		if open < 0 {
			return
		}
		// § 8(1): the body brace shares the declaration header's line.
		if join, ok := headerBraceJoin(document, open); ok {
			replacements = append(replacements, join)
		}
		close, ok := closeOf[open]
		if !ok {
			return
		}
		if replacement, ok := structuralBlockReplacements(text, document, open, close, commaSeparated); ok {
			replacements = append(replacements, replacement...)
		}
	}
	trailingStructComma := func(token lexer.Token) {
		start, ok := byOffset[token.ByteStart]
		if !ok {
			return
		}
		open := structuralBlockOpen(document, start)
		if open < 0 {
			return
		}
		if close, ok := closeOf[open]; ok {
			if replacement, ok := multilineStructTrailingComma(text, document, open, close); ok {
				replacements = append(replacements, replacement)
			}
		}
	}
	var visitStatement func(statement ast.Statement)
	visitStatement = func(statement ast.Statement) {
		switch node := statement.(type) {
		case *ast.TypeDeclStatement:
			switch {
			case node.StructType != nil && node.StructType.Bodyless:
				// `extern "C" type Name struct`: the next brace is not its own.
			case node.StructType != nil:
				expand(node.Token, true)
				trailingStructComma(node.Token)
			case node.Union:
				expand(node.Token, true)
			case node.RegisterType != nil:
				expand(node.Token, false)
			}
		case *ast.EnumDeclaration:
			expand(node.Token, true)
		case *ast.InterfaceDeclaration:
			expand(node.Token, false)
		case *ast.TargetGroup:
			expand(node.Token, false)
		case *ast.ImplStatement:
			expand(node.Token, false)
			for _, member := range node.Members {
				if nested, ok := member.(ast.Statement); ok {
					visitStatement(nested)
				}
			}
		}
	}
	for _, statement := range program.Statements {
		visitStatement(statement)
	}
	return replacements
}

// structuralBlockOpen returns the declaration's body brace: the first `{` at
// delimiter depth zero after the declaration keyword.
func structuralBlockOpen(document cst.Document, start int) int {
	depth := 0
	for index := start + 1; index < len(document.Elements); index++ {
		element := document.Elements[index]
		if element.Kind != cst.Token {
			continue
		}
		switch element.Token.Type {
		case lexer.LPAREN, lexer.LBRACKET:
			depth++
		case lexer.RPAREN, lexer.RBRACKET:
			depth--
		case lexer.LBRACE:
			if depth == 0 {
				return index
			}
		}
	}
	return -1
}

// structuralBlockReplacements computes the line breaks of one single-line
// block, or reports false when the block must stay unchanged.
func structuralBlockReplacements(text string, document cst.Document, open, close int, commaSeparated bool) ([]formatterReplacement, bool) {
	openSpan, closeSpan := document.Elements[open].Span, document.Elements[close].Span
	body := text[openSpan.End:closeSpan.Start]
	if strings.TrimSpace(body) == "" || strings.ContainsAny(body, "\n\r") {
		return nil, false
	}
	commas := []int{}
	depth := 0
	last := -1
	for index := open + 1; index < close; index++ {
		element := document.Elements[index]
		switch element.Kind {
		case cst.Comment:
			return nil, false
		case cst.Token:
			last = index
			switch element.Token.Type {
			case lexer.LPAREN, lexer.LBRACKET, lexer.LBRACE:
				depth++
			case lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE:
				depth--
			case lexer.COMMA:
				if depth == 0 {
					commas = append(commas, index)
				}
			}
		}
	}
	if last < 0 {
		return nil, false
	}
	breakAt := func(at int, prefix string) formatterReplacement {
		end := at
		for end < len(text) && isHorizontalFormatterByte(text[end]) {
			end++
		}
		start := at
		for start > openSpan.End && isHorizontalFormatterByte(text[start-1]) {
			start--
		}
		return formatterReplacement{start: start, end: end, text: prefix + "\n"}
	}
	replacements := []formatterReplacement{breakAt(openSpan.End, "")}
	if commaSeparated {
		for _, comma := range commas {
			if comma == last {
				continue
			}
			replacements = append(replacements, breakAt(document.Elements[comma].Span.End, ""))
		}
		trailing := ""
		if document.Elements[last].Token.Type != lexer.COMMA {
			trailing = ","
		}
		replacements = append(replacements, breakAt(document.Elements[last].Span.End, trailing))
	} else {
		replacements = append(replacements, breakAt(document.Elements[last].Span.End, ""))
	}
	return replacements, true
}

// multilineStructTrailingComma adds the trailing comma after the last field of
// an already multiline struct declaration body, placing it directly after the
// field and before any trailing comment. Struct fields are comma-separated by
// grammar, so the comma is never invented for a comma-free list; enum, union,
// and register bodies, whose grammar accepts line-break separators, are not
// handled here.
//
// Rules:
//   - rules/tooling/formatter.md — § 11(2) multiline trailing comma, § 11(7), § 15(1)
//   - rules/foundations/grammar.md — StructBody
func multilineStructTrailingComma(text string, document cst.Document, open, close int) (formatterReplacement, bool) {
	openSpan, closeSpan := document.Elements[open].Span, document.Elements[close].Span
	if !strings.ContainsAny(text[openSpan.End:closeSpan.Start], "\n\r") {
		return formatterReplacement{}, false
	}
	last := -1
	for index := open + 1; index < close; index++ {
		if document.Elements[index].Kind == cst.Token {
			last = index
		}
	}
	if last < 0 || document.Elements[last].Token.Type == lexer.COMMA {
		return formatterReplacement{}, false
	}
	end := document.Elements[last].Span.End
	return formatterReplacement{start: end, end: end, text: ","}, true
}
