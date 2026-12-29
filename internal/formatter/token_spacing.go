package formatter

import (
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// formatCSTTokenSpacing normalizes the horizontal gap between two adjacent
// real tokens on the same line when the parser has assigned either token a
// spacing role. Single-line list trailing commas are elided only in proven
// parenthesis/bracket groups. A gap that crosses a line break or holds a comment is never
// touched, so line structure, indentation, and comment placement are left to
// the later passes. Tokens without a spacing role keep their source spacing.
//
// Rules:
//   - rules/tooling/formatter.md — §6(4) declaration colon, §6(5) binary operators, §6(6) unary operators
//   - rules/tooling/formatter.md — §6(7) assignment and initialization operators
//   - rules/tooling/formatter.md — §15 named-type headers, contracts, and default clauses
//   - rules/tooling/formatter.md — §8(1)–(3) same-line opening braces and "} else {"
//   - rules/tooling/formatter.md — §18(1) control-flow braces, §18(12) canonical loop forms
//   - rules/tooling/formatter.md — §16(11) attached capture list
//   - rules/tooling/formatter.md — §22(11–13) token-preserving unit metadata spacing
//   - rules/tooling/formatter.md — §21(5) consuming call-site marker attachment
//   - rules/tooling/formatter.md — §25 "Malformed and incomplete source"
func formatCSTTokenSpacing(text string) string {
	return runLayoutPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		return tokenSpacingEdits(text, parsed)
	})
}

// tokenSpacingEdits computes the edits of formatCSTTokenSpacing against one shared snapshot.
func tokenSpacingEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := privateElements(parsed.Document)
	if hasUncertainConcreteSyntax(document) {
		return nil
	}
	document.ApplySingleLineDelimiterRoles(!parsed.Parse.HasErrors)

	replacements := []formatterReplacement{}
	previous := -1
	for index, element := range document.Elements {
		switch element.Kind {
		case cst.Whitespace:
			if strings.ContainsAny(element.Text, "\n\r") {
				previous = -1
			}
			continue
		case cst.Token:
			if element.HasRole(cst.SingleLineTrailingComma) {
				continue
			}
		default:
			previous = -1
			continue
		}
		if previous >= 0 {
			left := document.Elements[previous]
			if desired, ok := canonicalTokenGap(left, element); ok {
				start, end := left.Span.End, element.Span.Start
				if text[start:end] != desired {
					replacements = append(replacements, formatterReplacement{start: start, end: end, text: desired})
				}
			}
		}
		previous = index
	}
	return replacements
}

// canonicalTokenGap returns the canonical same-line gap between two adjacent
// tokens, or false when neither token's role determines it.
// Rules: rules/tooling/formatter.md — §6(4–7),§8(6–8),§11(1,4),§21(5),§22(11–13).
func canonicalTokenGap(left, right cst.Element) (string, bool) {
	switch {
	case left.Token.Type == lexer.MLIR_BODY || right.Token.Type == lexer.MLIR_BODY || left.HasRole(cst.MLIRBodyOpen):
		// § 33: the text and its braces stay together byte for byte.
		return "", false
	case left.HasRole(cst.ForeignQualifierSeparator) || right.HasRole(cst.ForeignQualifierSeparator):
		return "", true
	case left.HasRole(cst.MemberAccessSeparator) || right.HasRole(cst.MemberAccessSeparator):
		return "", true
	case left.HasRole(cst.UnitMetadataCompactToken) || right.HasRole(cst.UnitMetadataCompactToken):
		return "", true
	case right.HasRole(cst.LambdaCaptureListOpen), right.HasRole(cst.PostfixDelimiterOpen):
		return "", true
	case right.HasRole(cst.CompactDelimiterClose) || right.HasRole(cst.SingleLineComma):
		return "", true
	case left.HasRole(cst.PaddedDelimiterOpen) || right.HasRole(cst.PaddedDelimiterClose):
		return " ", true
	case left.HasRole(cst.CompactDelimiterOpen):
		return "", true
	case left.HasRole(cst.SingleLineComma):
		return " ", true
	case left.HasRole(cst.PrefixOperator) && right.HasRole(cst.PrefixOperator) &&
		left.Token.Type == right.Token.Type && (left.Token.Type == lexer.MINUS || left.Token.Type == lexer.PLUS):
		// Keep two signs from becoming a different maximal-munch token (--/++).
		// Rules: rules/tooling/formatter.md §29(2); rules/foundations/lexical_structure.md — operator tokens.
		return " ", true
	case left.HasRole(cst.PrefixOperator), right.HasRole(cst.EmptyCollectionLiteralClose):
		return "", true
	case right.HasRole(cst.DeclarationColon):
		return "", true
	case left.HasRole(cst.BinaryOperator) || right.HasRole(cst.BinaryOperator) ||
		left.HasRole(cst.AssignmentOperator) || right.HasRole(cst.AssignmentOperator):
		return " ", true
	case left.HasRole(cst.DeclarationColon) || left.HasRole(cst.SpacedKeyword) || right.HasRole(cst.SpacedBefore):
		return " ", true
	case right.HasRole(cst.ExecutableBlockOpen) || right.HasRole(cst.ControlBodyOpen) || right.HasRole(cst.AvailabilityBlockOpen):
		return " ", true
	}
	return "", false
}
