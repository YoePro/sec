package formatter

import (
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// matchArmRow is one single-line expression arm of a match body: its `=>`
// element, the token before it and its line.
type matchArmRow struct {
	arrow, previous, line int
}

// matchArmPadding aligns `=>` of consecutive single-line
// expression arms of one match body in one column. A block arm, an arm whose
// body continues on another line, a line with several arms, a comment before
// `=>`, an arm whose pattern starts on an earlier line, a blank line or a
// standalone comment ends the group. A group whose
// padding would exceed the configured maximum keeps one space before `=>`.
// Columns are those of the document given, which the role pass supplies as
// planned columns, moved by shift(offset): the columns that same-pass edits
// before the offset add on its line. The result maps each aligned arrow element to the number
// of spaces before it; the role pass writes that gap.
//
// Rules:
//   - rules/tooling/formatter.md — §18(3) match arm alignment (owner decision 2026-12-04)
//   - rules/tooling/formatter.md — §9(1–2), §9(8), §9(10) alignment anchors, groups and limit
func matchArmPadding(document cst.Document, maxPadding int, shift func(offset int) int) map[int]int {
	padding := map[int]int{}
	for _, group := range document.Groups {
		if group.Close < 0 || !document.Elements[group.Open].HasRole(cst.ControlBodyOpen) {
			continue
		}
		rows := []matchArmRow{}
		flush := func() {
			alignMatchArmGroup(document, rows, maxPadding, shift, padding)
			rows = rows[:0]
		}
		for _, row := range matchArmRows(document, group) {
			if row.previous < 0 {
				flush()
				continue
			}
			if len(rows) > 0 && row.line != rows[len(rows)-1].line+1 {
				flush()
			}
			rows = append(rows, row)
		}
		flush()
	}
	return padding
}

// matchArmRows returns every arm arrow directly inside a match body; an arm
// that cannot join an alignment group has previous < 0.
// Rules: rules/tooling/formatter.md — §18(3)–(4).
func matchArmRows(document cst.Document, group cst.DelimiterGroup) []matchArmRow {
	rows := []matchArmRow{}
	depth := 0
	arrowsOnLine := map[int]int{}
	// continuedLine marks a line that starts inside or at the end of a
	// multiline pattern; its arm does not align (§ 20(6)).
	continuedLine := map[int]bool{}
	line := -1
	for i := group.Open + 1; i < group.Close; i++ {
		element := document.Elements[i]
		if element.Kind != cst.Token {
			continue
		}
		if element.Token.Line != line {
			line = element.Token.Line
			switch element.Token.Type {
			case lexer.RPAREN, lexer.RBRACE, lexer.RBRACKET:
				continuedLine[line] = true
			default:
				continuedLine[line] = depth != 0
			}
		}
		switch element.Token.Type {
		case lexer.LPAREN, lexer.LBRACE, lexer.LBRACKET:
			depth++
		case lexer.RPAREN, lexer.RBRACE, lexer.RBRACKET:
			depth--
		}
		if depth == 0 && element.HasRole(cst.HandlerArrow) {
			arrowsOnLine[element.Token.Line]++
			rows = append(rows, matchArmRow{arrow: i, previous: -1, line: element.Token.Line})
		}
	}
	for index := range rows {
		row := &rows[index]
		if arrowsOnLine[row.line] != 1 || continuedLine[row.line] {
			continue
		}
		previous := row.arrow - 1
		for previous > group.Open && document.Elements[previous].Kind == cst.Whitespace && !strings.ContainsAny(document.Elements[previous].Text, "\n\r") {
			previous--
		}
		if document.Elements[previous].Kind != cst.Token || document.Elements[previous].Token.Line != row.line {
			continue
		}
		if !matchArmEndsOnLine(document, group, row.arrow) {
			continue
		}
		row.previous = previous
	}
	return rows
}

// matchArmEndsOnLine reports an expression arm body that is not a block and
// closes every delimiter it opens before the end of its line.
func matchArmEndsOnLine(document cst.Document, group cst.DelimiterGroup, arrow int) bool {
	depth := 0
	first := true
	for i := arrow + 1; i < group.Close; i++ {
		element := document.Elements[i]
		switch element.Kind {
		case cst.Whitespace:
			if strings.ContainsAny(element.Text, "\n\r") {
				return !first && depth == 0
			}
			continue
		case cst.Comment:
			continue
		case cst.Token:
		default:
			return false
		}
		if first && element.HasRole(cst.ExecutableBlockOpen) {
			return false
		}
		first = false
		switch element.Token.Type {
		case lexer.LPAREN, lexer.LBRACE, lexer.LBRACKET:
			depth++
		case lexer.RPAREN, lexer.RBRACE, lexer.RBRACKET:
			depth--
		}
	}
	return !first && depth == 0
}

// alignMatchArmGroup records the padding before each `=>` of one group.
// Rules: rules/tooling/formatter.md — §18(3), §9(10).
func alignMatchArmGroup(document cst.Document, rows []matchArmRow, maxPadding int, shift func(offset int) int, padding map[int]int) {
	ends := make([]int, len(rows))
	for i, row := range rows {
		previous := document.Elements[row.previous]
		_, end := previous.Token.EndPosition()
		ends[i] = end + shift(previous.Span.End)
	}
	if len(rows) < 2 {
		return
	}
	target := 0
	for _, end := range ends {
		target = max(target, end+1)
	}
	for _, end := range ends {
		if target-end > maxPadding {
			return
		}
	}
	for i, row := range rows {
		padding[row.arrow] = target - ends[i]
	}
}
