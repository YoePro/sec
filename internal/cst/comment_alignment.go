package cst

import (
	"strings"
	"unicode/utf8"

	"sec/internal/ast"
)

// StructuralColumnSpacing is the common space between structural columns.
// Rules: rules/tooling/formatter.md — §§9(3),12(6).
const StructuralColumnSpacing = 1

// TextChange replaces only a proved formatter-owned source interval.
// Rules: rules/tooling/formatter.md — §§5,9,12,25.
type TextChange struct {
	Start, End int
	Text       string
}

// CommentAlignment computes local nominal-table columns from grammatical table
// roles, actual delimiter parents and parser-owned comment attachments. Blank
// lines, standalone comments, nested blocks and explicit/implicit enum changes
// split groups. Literal contents cannot create boundaries or exempt a group.
// Code widths are measured from each row's first non-whitespace byte: every
// row of a group shares one structural level, so the columns are those of the
// final indented text even before indentation is written.
// Rules: rules/tooling/formatter.md — §§9(8–10a),12(4–6a),15(4a),22(4a).
func (d Document) CommentAlignment(maxPadding int) []TextChange {
	text := d.Text()
	lines := d.LineLayout()
	parents := make([]int, len(d.Elements))
	stack := []int{}
	opens, closes := map[int]int{}, map[int]int{}
	for _, g := range d.Groups {
		if g.Close >= 0 {
			opens[g.Open] = g.Close
			closes[g.Close] = g.Open
		}
	}
	for i := range d.Elements {
		parents[i] = -1
		if len(stack) > 0 {
			parents[i] = stack[len(stack)-1]
		}
		if _, ok := opens[i]; ok {
			stack = append(stack, i)
		}
		if _, ok := closes[i]; ok && len(stack) > 0 {
			stack = stack[:len(stack)-1]
		}
	}
	trailing := map[int]int{}
	for _, attachment := range d.Trivia {
		if attachment.Placement != ast.CommentTrailing {
			continue
		}
		for _, index := range attachment.Elements {
			element := d.Elements[index]
			if strings.ContainsAny(element.Text, "\r\n") {
				continue
			}
			line := element.Token.Line - 1
			if old, ok := trailing[line]; !ok || index < old {
				trailing[line] = index
			}
		}
	}
	type cell struct {
		line, codeEnd, comment int
		explicit               bool
	}
	changes := []TextChange{}
	for _, table := range d.Groups {
		if table.Close < 0 || !d.Elements[table.Open].HasRole(tableLayoutOpen) {
			continue
		}
		enum := d.Elements[table.Open].HasRole(enumLayoutOpen)
		var group []cell
		flush := func() {
			widest := 0
			exempt := enum && len(group) > 0
			for _, row := range group {
				widest = max(widest, utf8.RuneCountInString(text[lines[row.line].Body.Start:row.codeEnd]))
				exempt = exempt && row.explicit
			}
			drop := false
			for _, row := range group {
				if row.comment >= 0 && !exempt && widest-utf8.RuneCountInString(text[lines[row.line].Body.Start:row.codeEnd])+StructuralColumnSpacing > maxPadding {
					drop = true
				}
			}
			for _, row := range group {
				if row.comment < 0 {
					continue
				}
				padding := StructuralColumnSpacing
				if !drop {
					padding += widest - utf8.RuneCountInString(text[lines[row.line].Body.Start:row.codeEnd])
				}
				end := d.Elements[row.comment].Span.Start
				desired := strings.Repeat(" ", padding)
				if text[row.codeEnd:end] != desired {
					changes = append(changes, TextChange{row.codeEnd, end, desired})
				}
			}
			group = nil
		}
		first, last := d.Elements[table.Open].Token.Line-1, d.Elements[table.Close].Token.Line-1
		for line := first + 1; line < last && line < len(lines); line++ {
			row := lines[line]
			if row.Blank || row.Opaque || row.first < 0 || parents[row.first] != table.Open || row.delta != 0 || d.Elements[row.last].Span.End > row.Span.End {
				flush()
				continue
			}
			explicit := false
			for i := row.first; i <= row.last; i++ {
				explicit = explicit || d.Elements[i].HasRole(EnumValueAssignment)
			}
			if enum && len(group) > 0 && group[len(group)-1].explicit != explicit {
				flush()
			}
			comment := -1
			if index, ok := trailing[line]; ok {
				comment = index
			}
			codeEnd := row.Body.End
			if comment >= 0 {
				previous := comment - 1
				for previous >= 0 && d.Elements[previous].Kind == Whitespace {
					previous--
				}
				if previous < 0 {
					flush()
					continue
				}
				codeEnd = d.Elements[previous].Span.End
			}
			group = append(group, cell{line, codeEnd, comment, explicit})
		}
		flush()
	}
	return changes
}
