package formatter

import (
	"strings"
	"unicode/utf8"

	"sec/internal/cst"
	"sec/internal/lexer"
)

type formatterReplacement struct {
	start int
	end   int
	text  string
}

// formatPlannedCSTRoles formats only parser-proven concrete grammatical roles.
// Identical token spellings in other grammatical positions remain untouched.
//
// The pass runs on the line plan before
// indentation is written: role spacing and every column alignment (struct
// fields and tags, parameters, enum values, named types, registers and
// bindings) measure the columns the indentation emission will produce, from
// plannedDocument, instead of re-parsing already indented text.
//
// Rules:
//   - rules/tooling/formatter.md — §5 "Required syntax representation"
//   - rules/tooling/formatter.md — §6 "Horizontal whitespace"
//   - rules/declarations/generics.md — §12 "Multiple constraints"
//   - rules/foundations/lexical_structure.md — §10 "Contextual operator x"
//   - rules/foundations/operators.md — "Matrix multiplication operator x"
//   - rules/types/units.md — "Structural unit expressions"
//   - rules/tooling/testing.md — §5.1 "Canonical form"
//   - rules/tooling/testing.md — §41 "Formatter requirements"
//   - rules/memory/ownership.md — §21 "is available and is not available"
//   - rules/tooling/formatter.md — §18 "Control flow"
//   - rules/tooling/formatter.md — §20 "Patterns and destructuring"
//   - rules/tooling/formatter.md — §16(14–17) "attributes"
//   - rules/tooling/formatter.md — §16(12) "multiline capture lists"
//   - rules/tooling/formatter.md — §23 "assert, ranges, and step"
//   - rules/tooling/formatter.md — §15(4) enum assignment alignment
//   - rules/tooling/formatter.md — §7(6) and §9(2) named-type group alignment
//   - rules/tooling/formatter.md — §16(18–19),§22(1) declaration header modifiers
func formatPlannedCSTRoles(text string, indentationWidth, maxPadding int) string {
	return runLayoutPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		plan := newFormattingPlan(text, parsed, indentationWidth)
		return cstRoleEdits(text, plannedDocument(text, parsed, plan), maxPadding)
	})
}

// cstRoleEdits computes the edits of formatCSTRoles against one shared snapshot.
func cstRoleEdits(text string, parsed cst.ParsedDocument, maxPadding int) []formatterReplacement {
	document := parsed.Document

	replacements := []formatterReplacement{}
	arrowEdits := map[int]int{}
	removedHorizontalTrivia := map[[2]int]bool{}
	removeHorizontalTrivia := func(start, end int) {
		if start >= end {
			return
		}
		span := [2]int{start, end}
		if removedHorizontalTrivia[span] {
			return
		}
		removedHorizontalTrivia[span] = true
		replacements = append(replacements, formatterReplacement{start: start, end: end})
	}
	for elementIndex, element := range document.Elements {
		replacementText := ""
		start := element.Span.Start
		end := element.Span.End
		switch {
		case element.HasRole(cst.GenericConstraintConjunction):
			replacementText = " & "
		case element.HasRole(cst.ContextualMatrixOperator):
			replacementText = " x "
		case element.HasRole(cst.UnitAnnotationOpen):
			after := end
			for after < len(text) && isHorizontalFormatterByte(text[after]) {
				after++
			}
			removeHorizontalTrivia(end, after)
			continue
		case element.HasRole(cst.UnitAnnotationClose):
			before := start
			for before > 0 && isHorizontalFormatterByte(text[before-1]) {
				before--
			}
			removeHorizontalTrivia(before, start)
			continue
		case element.HasRole(cst.UnitExpressionCompactToken), element.HasRole(cst.HeaderCompoundHyphen):
			before := start
			for before > 0 && isHorizontalFormatterByte(text[before-1]) {
				before--
			}
			after := end
			for after < len(text) && isHorizontalFormatterByte(text[after]) {
				after++
			}
			removeHorizontalTrivia(before, start)
			removeHorizontalTrivia(end, after)
			continue
		case element.HasRole(cst.CallableParameterListOpen), element.HasRole(cst.ExecutionRequirementListOpen), element.HasRole(cst.LayoutModifierArgumentOpen), element.HasRole(cst.TypeArgumentListOpen):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			replacements = append(replacements, formatterReplacement{
				start: start,
				end:   end,
				text:  element.Text,
			})
			continue
		case element.HasRole(cst.CallableParameterListClose) || element.HasRole(cst.LambdaCaptureListClose) ||
			element.HasRole(cst.TypeArgumentListClose) || element.HasRole(cst.CommaListClose):
			var listGroup *cst.DelimiterGroup
			for groupIndex := range document.Groups {
				group := &document.Groups[groupIndex]
				if group.Close == elementIndex &&
					(document.Elements[group.Open].HasRole(cst.CallableParameterListOpen) ||
						document.Elements[group.Open].HasRole(cst.LambdaCaptureListOpen) ||
						document.Elements[group.Open].HasRole(cst.TypeArgumentListOpen) ||
						document.Elements[group.Open].HasRole(cst.CommaListOpen)) {
					listGroup = group
					break
				}
			}
			if listGroup == nil || !strings.Contains(text[document.Elements[listGroup.Open].Span.End:start], "\n") {
				continue
			}
			previous := elementIndex - 1
			for previous > listGroup.Open {
				kind := document.Elements[previous].Kind
				if kind != cst.Whitespace && kind != cst.Comment {
					break
				}
				previous--
			}
			if previous == listGroup.Open || document.Elements[previous].Kind != cst.Token ||
				document.Elements[previous].Token.Type == lexer.COMMA {
				continue
			}
			// A parameter list that ends in the bare `...` of a C variadic
			// signature has nothing after it (ffi.md §§ 26, 51).
			if document.Elements[previous].Token.Type == lexer.SPREAD && document.Elements[listGroup.Open].HasRole(cst.CallableParameterListOpen) {
				continue
			}
			// §11(3): a parameter, type-argument, argument, element, or field
			// list is multiline only when its closing delimiter sits on its own
			// line; a single item that hugs the delimiters, such as
			// Append(Value { ... }) or F(value: Result[...]), is not.
			if !strings.Contains(text[document.Elements[previous].Span.End:start], "\n") {
				continue
			}
			// §11(7): a struct literal may separate its fields by line layout
			// alone; only a field list that already uses commas gains one.
			if element.HasRole(cst.CommaListClose) && document.Elements[listGroup.Open].Token.Type == lexer.LBRACE &&
				!listUsesTopLevelComma(document, listGroup.Open, previous) {
				continue
			}
			replacements = append(replacements, formatterReplacement{
				start: document.Elements[previous].Span.End,
				end:   document.Elements[previous].Span.End,
				text:  ",",
			})
			continue
		case element.HasRole(cst.DeclarationGroupSeparator):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacementText = element.Text
			if end < len(text) && text[end] != '\n' && text[end] != '\r' {
				replacementText += " "
			}
			replacements = append(replacements, formatterReplacement{
				start: start,
				end:   end,
				text:  replacementText,
			})
			continue
		case element.HasRole(cst.MatchPatternPayloadOpen):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: element.Text})
			continue
		case element.HasRole(cst.MatchPatternPayloadClose):
			tokenStart := start
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			if start == 0 || text[start-1] == '\n' || text[start-1] == '\r' {
				start = tokenStart
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: element.Text})
			continue
		case element.HasRole(cst.MatchPatternFieldsOpen):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacementText = " " + element.Text
			if end < len(text) && text[end] != '\n' && text[end] != '\r' && text[end] != '}' {
				replacementText += " "
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: replacementText})
			continue
		case element.HasRole(cst.MatchPatternFieldsClose):
			tokenStart := start
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			sameLine := start > 0 && text[start-1] != '\n' && text[start-1] != '\r'
			if !sameLine {
				start = tokenStart
			}
			replacementText = element.Text
			if sameLine && text[start-1] != '{' {
				replacementText = " " + replacementText
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: replacementText})
			continue
		case element.HasRole(cst.MatchPatternFieldSeparator):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacementText = element.Text
			if end < len(text) && text[end] != '\n' && text[end] != '\r' {
				replacementText += " "
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: replacementText})
			continue
		case element.HasRole(cst.MatchPatternFieldColon):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: ": "})
			continue
		case element.HasRole(cst.MatchGuardKeyword):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: " where "})
			continue
		case element.HasRole(cst.HandlerArrow):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			arrowEdits[elementIndex] = len(replacements)
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: " => "})
			continue
		case element.HasRole(cst.SwitchCaseSeparator):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacementText = element.Text
			if end < len(text) && text[end] != '\n' && text[end] != '\r' {
				replacementText += " "
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: replacementText})
			continue
		case element.HasRole(cst.SwitchCaseColon):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: element.Text})
			continue
		case element.HasRole(cst.TestDeclarationName):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacements = append(replacements, formatterReplacement{
				start: start,
				end:   end,
				text:  " " + element.Text + " ",
			})
			continue
		case element.HasRole(cst.AvailabilityBlockOpen):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			replacements = append(replacements, formatterReplacement{
				start: start,
				end:   end,
				text:  " {",
			})
			continue
		case element.HasRole(cst.RangeOperator):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacements = append(replacements, formatterReplacement{
				start: start,
				end:   end,
				text:  element.Text,
			})
			continue
		case element.HasRole(cst.RangeOperatorOpenStart):
			// The missing lower bound leaves the preceding gap, such as the
			// one after `case`, to its own grammatical owner.
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: element.Text})
			continue
		case element.HasRole(cst.RangeOperatorOpenEnd):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: element.Text})
			continue
		case element.HasRole(cst.RangeStepKeyword):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			for end < len(text) && isHorizontalFormatterByte(text[end]) {
				end++
			}
			replacements = append(replacements, formatterReplacement{
				start: start,
				end:   end,
				text:  " step ",
			})
			continue
		case element.HasRole(cst.AttributedDeclarationStart):
			if elementIndex < 2 || document.Elements[elementIndex-1].Kind != cst.Whitespace ||
				!document.Elements[elementIndex-2].HasRole(cst.AttachedAttributeEnd) {
				continue
			}
			attributeEnd := document.Elements[elementIndex-2]
			indentStart := strings.LastIndexByte(text[:attributeEnd.Span.Start], '\n') + 1
			indentEnd := indentStart
			for indentEnd < attributeEnd.Span.Start && isHorizontalFormatterByte(text[indentEnd]) {
				indentEnd++
			}
			replacements = append(replacements, formatterReplacement{
				start: attributeEnd.Span.End,
				end:   start,
				text:  "\n" + text[indentStart:indentEnd],
			})
			continue
		default:
			continue
		}

		tokenStart := start
		for start > 0 && isHorizontalFormatterByte(text[start-1]) {
			start--
		}
		if start == 0 || text[start-1] == '\n' || text[start-1] == '\r' {
			// A token that starts its line keeps the line's indentation, which
			// belongs to the line plan (a leading operator of a multiline
			// infix layout, § 9(13)–(15)).
			start = tokenStart
			replacementText = strings.TrimLeft(replacementText, " ")
		}
		for end < len(text) && isHorizontalFormatterByte(text[end]) {
			end++
		}
		replacements = append(replacements, formatterReplacement{
			start: start,
			end:   end,
			text:  replacementText,
		})
	}
	replacements = append(replacements, structFieldAlignmentReplacements(document, maxPadding)...)
	replacements = append(replacements, parameterAlignmentReplacements(document, maxPadding)...)
	replacements = append(replacements, enumValueAlignmentReplacements(document, maxPadding)...)
	replacements = append(replacements, namedTypeAlignmentReplacements(document, maxPadding)...)
	if !parsed.Parse.HasErrors {
		replacements = append(replacements, bindingAlignmentReplacements(document, maxPadding)...)
	}
	// Match arms align on the columns the other role edits leave, so a
	// pattern whose spacing changes in this pass still aligns (§ 18(3)).
	for arrow, padding := range matchArmPadding(document, maxPadding, columnShift(text, replacements)) {
		if index, ok := arrowEdits[arrow]; ok {
			replacements[index].text = strings.Repeat(" ", padding) + "=> "
		}
	}
	return replacements
}

// columnShift returns, for a byte offset, how many columns the replacements
// lying wholly between the start of its line and the offset add to it.
// Rules: rules/tooling/formatter.md — § 9(1)–(2).
func columnShift(text string, replacements []formatterReplacement) func(offset int) int {
	return func(offset int) int {
		lineStart := strings.LastIndexByte(text[:offset], '\n') + 1
		shift := 0
		for _, replacement := range replacements {
			if replacement.start >= lineStart && replacement.end <= offset {
				shift += utf8.RuneCountInString(replacement.text) - utf8.RuneCountInString(text[replacement.start:replacement.end])
			}
		}
		return shift
	}
}

// canonicalUnitMetadataName maps every accepted migration spelling to the
// closed canonical metadata inventory.
//
// Rules:
//   - rules/types/units.md — "Unit metadata"
func canonicalUnitMetadataName(name string) (string, bool) {
	normalized := strings.ReplaceAll(strings.ToLower(name), "_", "")
	names := map[string]string{
		"longname": "LongName", "symbol": "Symbol", "baseunit": "BaseUnit",
		"status": "Status", "dimension": "Dimension", "kind": "Kind",
		"scale": "Scale", "system": "System", "transform": "Transform",
		"offset": "Offset", "origin": "Origin", "logbase": "LogBase",
		"logfactor": "LogFactor", "reference": "Reference",
	}
	canonical, ok := names[normalized]
	return canonical, ok
}

func isHorizontalFormatterByte(value byte) bool {
	return value == ' ' || value == '\t'
}

// listUsesTopLevelComma reports a comma separator directly inside the list
// that opens at open, ignoring commas nested in inner delimiter groups.
func listUsesTopLevelComma(document cst.Document, open, last int) bool {
	depth := 0
	for index := open + 1; index < last; index++ {
		element := document.Elements[index]
		if element.Kind != cst.Token {
			continue
		}
		switch element.Token.Type {
		case lexer.LPAREN, lexer.LBRACKET, lexer.LBRACE:
			depth++
		case lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE:
			depth--
		case lexer.COMMA:
			if depth == 0 {
				return true
			}
		}
	}
	return false
}
