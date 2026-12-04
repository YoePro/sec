package formatter

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/cst"
	"sec/internal/lexer"
)

// formatHardwareDeclarations writes each well-formed `hardware` fact
// declaration canonically: `hardware <category> <Name> {`, one `name: value,`
// member per line in source order with a trailing comma, then `}`. Values keep
// their exact spelling (integer radix, string text, qualified enum cases) and
// lists print as `[a, b]`. A declaration containing a comment, or one the
// parser marked invalid, is left to the general token formatting so no
// comment or recovery text is lost. The declaration's extent and its comments
// come from the shared CST snapshot (parser-owned syntax span and comment
// elements), not from a byte scan of the source.
//
// Rules:
//   - rules/foundations/grammar.md — HardwareDeclaration (Amendment MD-111)
//   - rules/corrections/applied/MD-111-hardware-facts-approved-decision-20261030-20261121.md — §§ 3(6), 13(3)
func formatHardwareDeclarations(text string) string {
	if !strings.Contains(text, "hardware") {
		return text
	}
	return runLayoutPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		return hardwareDeclarationEdits(text, parsed)
	})
}

// hardwareDeclarationEdits computes the edits of formatHardwareDeclarations against one shared snapshot.
func hardwareDeclarationEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	elements := document.ASTIndexes()
	var replacements []formatterReplacement
	for _, statement := range parsed.Program.Statements {
		declaration, ok := statement.(*ast.HardwareDeclaration)
		if !ok || declaration.Invalid || declaration.Name == nil {
			continue
		}
		// The parser-owned span may begin at source-selection attributes;
		// only the declaration from its `hardware` keyword is rewritten.
		span, ok := document.SyntaxSpan(declaration)
		keyword, found := elements[declaration.Token.ByteStart]
		if !found {
			continue
		}
		start := document.Elements[keyword].Span.Start
		if !ok || start < span.Start || start >= span.End || !strings.HasSuffix(text[span.Start:span.End], "}") || hardwareSpanHasComment(document, span) {
			continue
		}
		canonical, ok := canonicalHardwareDeclaration(document, start, span.End)
		if !ok {
			continue
		}
		replacements = append(replacements, formatterReplacement{start: start, end: span.End, text: canonical})
	}
	return replacements
}

// hardwareSpanHasComment reports a comment element inside the declaration's
// parser-owned span; such a declaration is left to general token formatting.
// Rules: rules/tooling/formatter.md — § 5(2), § 12.
func hardwareSpanHasComment(document cst.Document, span cst.Span) bool {
	for _, element := range document.Elements {
		if element.Kind == cst.Comment && element.Span.Start >= span.Start && element.Span.End <= span.End {
			return true
		}
	}
	return false
}

// canonicalHardwareDeclaration renders `hardware <category> <Name> {`, one
// `name: value,` member per line and `}` from the declaration's CST tokens in
// [start, end): the header keyword, category and name tokens, and for each
// member (a token with the parser-owned HardwareMemberName role) the value
// tokens after its colon up to the separating comma, the next member or the
// closing brace. Value tokens keep their exact spelling; a list prints as
// `[a, b]` and a dotted path without spaces. It reports false for any token
// sequence outside that shape.
// Rules: rules/tooling/formatter.md — § 5(2)–(5); rules/foundations/grammar.md — HardwareDeclaration (Amendment MD-111).
func canonicalHardwareDeclaration(document cst.Document, start, end int) (string, bool) {
	tokens := []cst.Element{}
	for _, element := range document.Elements {
		if element.Span.Start >= start && element.Span.End <= end && element.Kind == cst.Token {
			tokens = append(tokens, element)
		}
	}
	if len(tokens) < 5 || tokens[3].Token.Type != lexer.LBRACE || tokens[len(tokens)-1].Token.Type != lexer.RBRACE {
		return "", false
	}
	var out strings.Builder
	out.WriteString(tokens[0].Text + " " + tokens[1].Text + " " + tokens[2].Text + " {\n")
	body := tokens[4 : len(tokens)-1]
	for i := 0; i < len(body); {
		if !body[i].HasRole(cst.HardwareMemberName) || i+1 >= len(body) || body[i+1].Token.Type != lexer.COLON {
			return "", false
		}
		name := body[i].Text
		i += 2
		value := []cst.Element{}
		depth := 0
		for ; i < len(body); i++ {
			token := body[i]
			if depth == 0 && (token.HasRole(cst.HardwareMemberName) || token.Token.Type == lexer.COMMA) {
				break
			}
			switch token.Token.Type {
			case lexer.LBRACKET:
				depth++
			case lexer.RBRACKET:
				depth--
			}
			value = append(value, token)
		}
		if i < len(body) && body[i].Token.Type == lexer.COMMA {
			i++
		}
		rendered, ok := hardwareValueText(value)
		if !ok {
			return "", false
		}
		out.WriteString(name + ": " + rendered + ",\n")
	}
	out.WriteString("}")
	return out.String(), true
}

// hardwareValueText joins value tokens without spaces, writing each list
// separator as ", " and dropping a trailing comma before `]`.
// Rules: rules/foundations/grammar.md — HardwareDeclaration values.
func hardwareValueText(value []cst.Element) (string, bool) {
	if len(value) == 0 {
		return "", false
	}
	var out strings.Builder
	for i, token := range value {
		if token.Token.Type == lexer.COMMA {
			if i+1 < len(value) && value[i+1].Token.Type == lexer.RBRACKET {
				continue
			}
			out.WriteString(", ")
			continue
		}
		out.WriteString(token.Text)
	}
	return out.String(), true
}
