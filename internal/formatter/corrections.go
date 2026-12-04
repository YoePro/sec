package formatter

import (
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/cst"
	"sec/internal/lexer"
)

// fixRedundantNestedParentheses removes the inner pair when one complete
// parenthesized CST group is the sole non-trivia content of another. Removing
// the inner pair preserves grouping and, for calls such as Call((value)),
// preserves the outer call delimiter. Comments between the two groups make
// the rewrite ineligible so their concrete attachment is not guessed.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting.
//
// Rules:
//   - rules/tooling/formatter.md — §17(13) parenthesis preservation
//   - rules/tooling/formatter.md — §26 "Language Corrections model"
//   - rules/tooling/formatter.md — §27(19) redundant expression parentheses
func fixRedundantNestedParentheses(text string) string {
	return runFormatPass(text, redundantNestedParenthesesEdits)
}

// redundantNestedParenthesesEdits computes the edits of fixRedundantNestedParentheses against one shared snapshot.
func redundantNestedParenthesesEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	if len(document.Diagnostics) > 0 || len(document.UnmatchedClosers) > 0 {
		return nil
	}

	removals := make([]formatterReplacement, 0)
	for _, inner := range document.Groups {
		if inner.Parent < 0 || inner.Close < 0 || inner.Parent >= len(document.Groups) {
			continue
		}
		outer := document.Groups[inner.Parent]
		if outer.Close < 0 ||
			document.Elements[outer.Open].Token.Type != lexer.LPAREN ||
			document.Elements[inner.Open].Token.Type != lexer.LPAREN {
			continue
		}
		if !onlyWhitespaceElements(document.Elements[outer.Open+1:inner.Open]) ||
			!onlyWhitespaceElements(document.Elements[inner.Close+1:outer.Close]) {
			continue
		}
		removals = append(removals,
			formatterReplacement{start: document.Elements[inner.Open].Span.Start, end: document.Elements[inner.Open].Span.End},
			formatterReplacement{start: document.Elements[inner.Close].Span.Start, end: document.Elements[inner.Close].Span.End},
		)
	}
	return removals
}

// fixRedundantControlConditionParentheses removes a complete outer grouping
// pair only when the parser proves that it owns the whole if/while condition or
// switch subject and that the following body parsed successfully. A pair with
// a brace inside stays: parentheses keep a try handler, struct literal or
// lambda from being taken for the statement body once the group is gone.
//
// Rules:
//   - rules/tooling/formatter.md — §26 "Language Corrections model"
//   - rules/tooling/formatter.md — §27(17–18) control-condition parentheses
func fixRedundantControlConditionParentheses(text string) string {
	return runFormatPass(text, redundantControlConditionEdits)
}

// redundantControlConditionEdits computes the edits of fixRedundantControlConditionParentheses against one shared snapshot.
func redundantControlConditionEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document

	removals := make([]formatterReplacement, 0)
	opens := []int{}
	for index, element := range document.Elements {
		if !element.HasRole(cst.RedundantControlConditionDelimiter) {
			continue
		}
		if element.Token.Type == lexer.LPAREN {
			opens = append(opens, index)
			continue
		}
		if len(opens) == 0 {
			continue
		}
		open := opens[len(opens)-1]
		opens = opens[:len(opens)-1]
		if containsBraceElement(document.Elements[open+1 : index]) {
			continue
		}
		for _, delimiter := range []cst.Element{document.Elements[open], element} {
			removals = append(removals, formatterReplacement{start: delimiter.Span.Start, end: delimiter.Span.End})
		}
	}
	return removals
}

func containsBraceElement(elements []cst.Element) bool {
	for _, element := range elements {
		if element.Token.Type == lexer.LBRACE {
			return true
		}
	}
	return false
}

func onlyWhitespaceElements(elements []cst.Element) bool {
	for _, element := range elements {
		if element.Kind != cst.Whitespace {
			return false
		}
	}
	return true
}

// fixLegacyAssignedNamedType rewrites the legacy assigned named-type form
// `type Name = T` to the canonical `type Name T`, which has the same nominal
// meaning. The compact variant form `type Name = A B ...` is never rewritten
// because its enum or union replacement is not uniquely determined, and no
// rewrite happens when a comment sits next to the `=`.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting.
//
// Rules:
//   - rules/tooling/formatter.md — § 27(33)–(35)
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 3.10–3.11, 4.4–4.5
func fixLegacyAssignedNamedType(text string) string {
	return runFormatPass(text, legacyAssignedNamedTypeEdits)
}

// legacyAssignedNamedTypeEdits computes the edits of fixLegacyAssignedNamedType against one shared snapshot.
func legacyAssignedNamedTypeEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	program := parsed.Program
	if program == nil {
		return nil
	}
	replacements := []formatterReplacement{}
	for _, statement := range program.Statements {
		declaration, ok := statement.(*ast.TypeDeclStatement)
		if !ok || declaration.AssignedType == nil || len(declaration.Variants) > 0 || declaration.AssignToken.Type != lexer.ASSIGN {
			continue
		}
		start, end := declaration.AssignToken.ByteStart, declaration.AssignToken.ByteEnd
		if start <= 0 || end > len(text) || text[start:end] != "=" {
			continue
		}
		for start > 0 && (text[start-1] == ' ' || text[start-1] == '\t') {
			start--
		}
		for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
			end++
		}
		if end >= len(text) || text[end] == '\n' || text[end] == '\r' || strings.HasPrefix(text[end:], "/") {
			continue
		}
		replacements = append(replacements, formatterReplacement{start: start, end: end, text: " "})
	}
	return replacements
}

// fixMissingListSeparators inserts the comma that the parser proved missing
// between two items of a comma-separated list written on separate lines:
// struct fields, parameters, call arguments, and array literal elements. The
// parser's repair reaches the CST as a virtual missing-token node with an
// exact anchor directly after the previous item's last token, so the comma
// lands after the item and before any trailing comment. Same-line
// adjacency and lists whose grammar already accepts a line break (enum,
// union, register, struct literal) are never rewritten.
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting.
//
// Rules:
//   - rules/tooling/formatter.md — § 27(37) missing list separators
//   - rules/compiler/parser_recovery.md — "Missing comma"
func fixMissingListSeparators(text string) string {
	return runFormatPass(text, missingListSeparatorEdits)
}

// missingListSeparatorEdits inserts the parser-proved missing commas of one
// snapshot.
// Rules: rules/tooling/formatter.md — § 27(37).
func missingListSeparatorEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	offsets := []int{}
	seen := map[int]bool{}
	for _, node := range document.Recovery {
		if node.Kind != cst.MissingToken || !node.AnchorExact ||
			len(node.Expected) != 1 || node.Expected[0] != lexer.COMMA {
			continue
		}
		offset := node.Span.Start
		if offset <= 0 || offset > len(text) || seen[offset] || text[offset-1:offset] == "," {
			continue
		}
		seen[offset] = true
		offsets = append(offsets, offset)
	}
	edits := make([]formatterReplacement, 0, len(offsets))
	for _, offset := range offsets {
		edits = append(edits, formatterReplacement{start: offset, end: offset, text: ","})
	}
	return edits
}

// fixLegacyTargetDirective migrates the file-level `#target(os:, arch:)`
// compatibility form to the canonical file-level `@target(...)` with the
// same meaning: both select the whole file for matching plans, and the
// compatibility form's `arch: "any"` is no arch restriction, so it is
// omitted. Ordinary formatting never performs it (attributes.md § 25(5)).
//
// This is an opt-in Language Correction and must never run during ordinary
// formatting.
//
// Rules:
//   - rules/foundations/attributes.md — § 25 "#target compatibility form"
//   - rules/tooling/formatter.md — § 26 "Language Corrections model"
func fixLegacyTargetDirective(text string) string {
	return runFormatPass(text, legacyTargetDirectiveEdits)
}

// legacyTargetDirectiveEdits rewrites the first file-level `#target` form of
// one snapshot.
// Rules: rules/foundations/attributes.md — § 25; rules/tooling/formatter.md — § 26.
func legacyTargetDirectiveEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	program := parsed.Program
	if program == nil || parsed.Parse.HasErrors {
		return nil
	}
	for _, statement := range program.Statements {
		directive, ok := statement.(*ast.TargetDirective)
		if !ok || directive.Canonical || directive.OS == "" || directive.Arch == "" {
			continue
		}
		start := directive.Token.ByteStart
		if start < 0 || start >= len(text) || text[start] != '#' {
			return nil
		}
		end := strings.IndexByte(text[start:], ')')
		if end < 0 || strings.Contains(text[start:start+end], "\n") {
			return nil
		}
		replacement := "@target(os: " + strconv.Quote(directive.OS)
		if directive.Arch != "any" {
			replacement += ", arch: " + strconv.Quote(directive.Arch)
		}
		replacement += ")"
		return []formatterReplacement{{start: start, end: start + end + 1, text: replacement}}
	}
	return nil
}
