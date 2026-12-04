package formatter

import (
	"sort"

	"sec/internal/cst"
)

// continuationLevels returns, per line-layout row, the extra indentation
// levels of the CST-owned continuation relations (return, if, let and
// assignment values) that start on that row. The levels join the row's
// structural level in the one indentation emission, so continuation lines
// are never re-indented after indentation; nested expressions compose
// without altering operators or literals.
// Rules: rules/tooling/formatter.md — §4(8), §5, §6(3), §9(15), §25, §29.
func continuationLevels(parsed cst.ParsedDocument, layout []cst.LineLayout) map[int]int {
	document := parsed.Document
	if hasUncertainConcreteSyntax(document) || parsed.Parse.HasErrors || parsed.Program == nil {
		return nil
	}
	levels := map[int]int{}
	for _, continuation := range document.ExpressionContinuations {
		start := document.Elements[continuation.Element].Span.Start
		row := sort.Search(len(layout), func(i int) bool { return layout[i].Span.End >= start })
		if row < len(layout) && !layout[row].Opaque {
			levels[row]++
		}
	}
	return levels
}
