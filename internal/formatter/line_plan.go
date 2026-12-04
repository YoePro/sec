package formatter

import (
	"sort"
	"unicode/utf8"

	"sec/internal/cst"
)

// linePlan is the formatter's line plan for one snapshot: every physical line
// of the CST line layout with its planned indentation column (structural
// level plus continuation levels, or an explicit column chosen by a layout
// rule). Passes that run before indentation is written measure widths and
// place lines against this plan instead of against already indented text.
// Rules: rules/tooling/formatter.md — §§ 5, 6, 8, 9(13)–(15), 11, 29.
type linePlan struct {
	layout           []cst.LineLayout
	continuations    map[int]int
	columns          map[int]int
	indentationWidth int
}

// newLinePlan builds the plan of one snapshot.
// Rules: rules/tooling/formatter.md — § 6(1)–(3).
func newLinePlan(parsed cst.ParsedDocument, indentationWidth int) linePlan {
	layout := parsed.Document.LineLayout()
	return linePlan{
		layout:           layout,
		continuations:    continuationLevels(parsed, layout),
		columns:          map[int]int{},
		indentationWidth: indentationWidth,
	}
}

// row returns the layout row that contains offset.
func (plan linePlan) row(offset int) int {
	row := sort.Search(len(plan.layout), func(i int) bool { return plan.layout[i].Span.End >= offset })
	if row >= len(plan.layout) {
		return len(plan.layout) - 1
	}
	return row
}

// rowColumn returns the planned indentation column of a layout row.
// Rules: rules/tooling/formatter.md — § 6(1)–(3).
func (plan linePlan) rowColumn(row int) int {
	if column, ok := plan.columns[row]; ok {
		return column
	}
	return (plan.layout[row].Level + plan.continuations[row]) * plan.indentationWidth
}

// column returns the planned indentation column of the line containing offset.
func (plan linePlan) column(offset int) int {
	if len(plan.layout) == 0 {
		return 0
	}
	return plan.rowColumn(plan.row(offset))
}

// newFormattingPlan builds the complete line plan of one snapshot: structural
// and continuation levels plus the explicit columns of multiline infix and
// member-chain values and of block-comment star lines.
// Rules: rules/tooling/formatter.md — §§ 6, 9(13)–(15), 12(8), 17(6)–(7).
func newFormattingPlan(text string, parsed cst.ParsedDocument, indentationWidth int) linePlan {
	plan := newLinePlan(parsed, indentationWidth)
	applyValueLayoutColumns(text, parsed, plan)
	applyBlockCommentColumns(text, parsed, plan)
	return plan
}

// plannedDocument returns a copy of the snapshot whose token and comment
// columns are those the indentation emission will write: each element on an
// ordinary row is moved by the difference between the row's planned column
// and its current indentation. Column alignment measured on this view is the
// alignment of the final text, although the text is not yet indented.
// Rules: rules/tooling/formatter.md — §§ 9, 12(4)–(6a), 15(4).
func plannedDocument(text string, parsed cst.ParsedDocument, plan linePlan) cst.ParsedDocument {
	document := privateElements(parsed.Document)
	for i, element := range document.Elements {
		if (element.Kind != cst.Token && element.Kind != cst.Comment) || element.Token.Line <= 0 || len(plan.layout) == 0 {
			continue
		}
		row := plan.row(element.Span.Start)
		line := plan.layout[row]
		if line.Opaque || line.Blank || element.Span.Start < line.Body.Start {
			continue
		}
		column := plan.rowColumn(row) + utf8.RuneCountInString(text[line.Body.Start:element.Span.Start]) + 1
		shift := column - element.Token.Column
		if shift == 0 {
			continue
		}
		element.Token.Column = column
		if element.Token.EndLine == element.Token.Line && element.Token.EndColumn > 0 {
			element.Token.EndColumn += shift
		}
		document.Elements[i] = element
	}
	parsed.Document = document
	return parsed
}
