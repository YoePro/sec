package formatter

import (
	"sort"
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// formatExecutableBlockBreaks gives every parser-confirmed executable block
// (function, lambda, control-flow and try-handler bodies) and switch or match
// body its canonical brace lines before indentation is computed: content that
// follows the opening brace on its line moves to the next line, a closing
// brace that follows content moves to a line of its own, and an empty block
// gets its own closing line. A line comment after the opening brace stays
// attached to it. In a switch body a case body that shares its label's line
// and opens an executable block there moves below the label (§ 18(10)); one-line
// case tables such as `case 'a': return A` keep their authored form (owner
// decision 2026-12-04). A switch or match body that holds an executable block
// is treated as multiline, and an arm that follows an arm block's closing
// brace on the same line starts its own line. An opening body brace on a line
// of its own moves up to its header, and `else` on the line after a closing
// brace joins it (`} else`). Only line breaks are inserted;
// the CST line layout owns every level, so one-line blocks are no longer
// expanded and re-indented after indentation.
//
// Rules:
//   - rules/tooling/formatter.md — §8(1), §8(3–8) "Brace placement", §18(3)–(10), §29(1–3)
func formatExecutableBlockBreaks(text string) string {
	// A break inside a one-line body makes its enclosing block multiline, so
	// the breaks are recomputed until no line changes.
	for {
		next := executableBlockBreakRound(text)
		if next == text {
			return text
		}
		text = next
	}
}

// executableBlockBreakRound inserts the brace-line breaks of one snapshot.
// Rules: rules/tooling/formatter.md — §8(3–8), §18(3)–(10).
func executableBlockBreakRound(text string) string {
	return runLayoutPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		return executableBlockBreakEdits(text, parsed)
	})
}

// executableBlockBreakEdits computes the edits of executableBlockBreakRound against one shared snapshot.
func executableBlockBreakEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	if parsed.Parse.HasErrors {
		return nil
	}
	document := parsed.Document
	breaks := map[[2]int]bool{}
	joins := []formatterReplacement{}
	for index, element := range document.Elements {
		// § 8(3): `} else` shares the closing brace's line.
		if element.Kind == cst.Token && element.Token.Type == lexer.ELSE {
			if join, ok := lineJoin(document, index, func(previous cst.Element) bool { return previous.HasRole(cst.ExecutableBlockClose) }); ok {
				joins = append(joins, join)
			}
		}
		// § 33: `mlir {` ends the signature's line like any body brace.
		if element.HasRole(cst.MLIRBodyMarker) || element.HasRole(cst.MLIRBodyOpen) {
			if join, ok := headerBraceJoin(document, index); ok {
				joins = append(joins, join)
			}
		}
	}
	for _, group := range document.Groups {
		if group.Close < 0 {
			continue
		}
		executable := document.Elements[group.Open].HasRole(cst.ExecutableBlockOpen) && document.Elements[group.Close].HasRole(cst.ExecutableBlockClose)
		if !executable && !document.Elements[group.Open].HasRole(cst.ControlBodyOpen) {
			continue
		}
		if join, ok := headerBraceJoin(document, group.Open); ok {
			joins = append(joins, join)
		}
		open, close := document.Elements[group.Open], document.Elements[group.Close]
		if !strings.Contains(text[open.Span.End:close.Span.Start], "\n") && !executable && !containsExecutableBlock(document, group) {
			continue
		}
		if executable && nextNonHorizontal(document, group.Open) == group.Close {
			// An empty block still gets its own closing line (§ 8(7) keeps
			// only declaration blocks compact).
			if start, end, ok := sameLineGap(document, group.Open, 1); ok {
				breaks[[2]int{start, end}] = true
			}
			continue
		}
		if start, end, ok := sameLineGap(document, group.Open, 1); ok && end < close.Span.Start {
			if next := nextNonHorizontal(document, group.Open); next >= 0 && !isLineComment(document.Elements[next]) {
				breaks[[2]int{start, end}] = true
			}
		}
		if start, end, ok := sameLineGap(document, group.Close, -1); ok && start > open.Span.End {
			breaks[[2]int{start, end}] = true
		}
		if !executable {
			for _, armClose := range armBlockCloses(document, group) {
				if start, end, ok := sameLineGap(document, armClose, 1); ok {
					if next := nextNonHorizontal(document, armClose); next >= 0 && next != group.Close && !isLineComment(document.Elements[next]) &&
						(document.Elements[next].Kind != cst.Token || document.Elements[next].Token.Type != lexer.COMMA) {
						breaks[[2]int{start, end}] = true
					}
				}
			}
			for _, colon := range switchLabelColons(document, group) {
				if start, end, ok := sameLineGap(document, colon, 1); ok {
					if next := nextNonHorizontal(document, colon); next >= 0 && !isLineComment(document.Elements[next]) && opensBlockOnLine(document, colon) {
						breaks[[2]int{start, end}] = true
					}
				}
			}
		}
	}
	if len(breaks) == 0 && len(joins) == 0 {
		return nil
	}
	replacements := joins
	for span := range breaks {
		replacements = append(replacements, formatterReplacement{start: span[0], end: span[1], text: "\n"})
	}
	sort.Slice(replacements, func(i, j int) bool { return replacements[i].start < replacements[j].start })
	return replacements
}

// headerBraceJoin moves an opening body brace that starts its own line up to
// the end of its header: the line break before it becomes one space. A brace
// after a comment keeps its line, since the comment ends the header's line.
// Rules: rules/tooling/formatter.md — § 8(1).
func headerBraceJoin(document cst.Document, open int) (formatterReplacement, bool) {
	return lineJoin(document, open, func(cst.Element) bool { return true })
}

// lineJoin replaces the line break between element index and the token before
// it with one space when only whitespace separates them and accept admits
// that token.
// Rules: rules/tooling/formatter.md — § 8(1), § 8(3).
func lineJoin(document cst.Document, index int, accept func(previous cst.Element) bool) (formatterReplacement, bool) {
	gap := index - 1
	if gap < 1 || document.Elements[gap].Kind != cst.Whitespace || !strings.ContainsAny(document.Elements[gap].Text, "\n\r") {
		return formatterReplacement{}, false
	}
	previous := document.Elements[gap-1]
	if previous.Kind != cst.Token || !accept(previous) {
		return formatterReplacement{}, false
	}
	return formatterReplacement{start: document.Elements[gap].Span.Start, end: document.Elements[gap].Span.End, text: " "}, true
}

// sameLineGap returns the horizontal-whitespace span between element index
// and its neighbor in direction (+1 after, -1 before) when that neighbor is a
// token or comment on the same line.
// Rules: rules/tooling/formatter.md — §8(3–8).
func sameLineGap(document cst.Document, index, direction int) (int, int, bool) {
	at := index + direction
	start, end := document.Elements[index].Span.End, document.Elements[index].Span.End
	if direction < 0 {
		start, end = document.Elements[index].Span.Start, document.Elements[index].Span.Start
	}
	if at >= 0 && at < len(document.Elements) && document.Elements[at].Kind == cst.Whitespace {
		if strings.ContainsAny(document.Elements[at].Text, "\n\r") {
			return 0, 0, false
		}
		start, end = document.Elements[at].Span.Start, document.Elements[at].Span.End
		at += direction
	}
	if at < 0 || at >= len(document.Elements) {
		return 0, 0, false
	}
	switch document.Elements[at].Kind {
	case cst.Token, cst.Comment:
		return start, end, true
	}
	return 0, 0, false
}

// nextNonHorizontal returns the first element after index that is not
// horizontal whitespace, or -1.
func nextNonHorizontal(document cst.Document, index int) int {
	for i := index + 1; i < len(document.Elements); i++ {
		element := document.Elements[i]
		if element.Kind == cst.Whitespace && !strings.ContainsAny(element.Text, "\n\r") {
			continue
		}
		return i
	}
	return -1
}

// isLineComment reports a `//` comment element.
func isLineComment(element cst.Element) bool {
	return element.Kind == cst.Comment && strings.HasPrefix(element.Text, "//")
}

// switchLabelColons returns the element indexes of the `:` that ends each
// `case` or `default` label directly inside a switch body group; colons inside
// nested delimiters of an alternative are skipped. A match body has no labels
// and yields none.
// Rules: rules/tooling/formatter.md — §18(7)–(10a).
func switchLabelColons(document cst.Document, group cst.DelimiterGroup) []int {
	colons := []int{}
	depth, label := 0, false
	for i := group.Open + 1; i < group.Close; i++ {
		element := document.Elements[i]
		if element.Kind != cst.Token {
			continue
		}
		switch element.Token.Type {
		case lexer.LPAREN, lexer.LBRACE, lexer.LBRACKET:
			depth++
		case lexer.RPAREN, lexer.RBRACE, lexer.RBRACKET:
			depth--
		case lexer.CASE, lexer.DEFAULT:
			if depth == 0 {
				label = true
			}
		case lexer.COLON:
			if depth == 0 && label {
				colons = append(colons, i)
				label = false
			}
		}
	}
	return colons
}

// opensBlockOnLine reports an executable block opening brace after element
// index on the same physical line.
// Rules: rules/tooling/formatter.md — §8(3–8), §18(10).
func opensBlockOnLine(document cst.Document, index int) bool {
	for i := index + 1; i < len(document.Elements); i++ {
		element := document.Elements[i]
		if element.Kind == cst.Whitespace && strings.ContainsAny(element.Text, "\n\r") {
			return false
		}
		if element.HasRole(cst.ExecutableBlockOpen) {
			return true
		}
	}
	return false
}

// containsExecutableBlock reports an executable block opening brace inside a
// delimiter group.
// Rules: rules/tooling/formatter.md — §8(3–8).
func containsExecutableBlock(document cst.Document, group cst.DelimiterGroup) bool {
	for i := group.Open + 1; i < group.Close; i++ {
		if document.Elements[i].HasRole(cst.ExecutableBlockOpen) {
			return true
		}
	}
	return false
}

// armBlockCloses returns the closing braces of the arm blocks directly inside
// a switch or match body group: executable blocks whose opening brace follows
// an arm's `=>`. Statement blocks of a case body (`if … { } else { }`) and
// blocks nested in further delimiters are not arm blocks.
// Rules: rules/tooling/formatter.md — §18(3)–(4).
func armBlockCloses(document cst.Document, group cst.DelimiterGroup) []int {
	closes := []int{}
	depth, previous := 0, -1
	arms := []bool{}
	for i := group.Open + 1; i < group.Close; i++ {
		element := document.Elements[i]
		if element.Kind != cst.Token {
			continue
		}
		switch element.Token.Type {
		case lexer.LPAREN, lexer.LBRACE, lexer.LBRACKET:
			arms = append(arms, depth == 0 && element.HasRole(cst.ExecutableBlockOpen) && previous >= 0 && document.Elements[previous].HasRole(cst.HandlerArrow))
			depth++
		case lexer.RPAREN, lexer.RBRACE, lexer.RBRACKET:
			depth--
			if len(arms) > 0 {
				arm := arms[len(arms)-1]
				arms = arms[:len(arms)-1]
				if depth == 0 && arm && element.HasRole(cst.ExecutableBlockClose) {
					closes = append(closes, i)
				}
			}
		}
		previous = i
	}
	return closes
}
