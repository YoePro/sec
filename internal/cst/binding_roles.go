package cst

import (
	"reflect"
	"sort"

	"sec/internal/ast"
)

// recordBindingExtent records a let binding name and the last real token of
// its initializer; applyLineFacts marks the name BindingMultiline when that
// token lies on a later line, which keeps multiline initializer expressions,
// including unparenthesized operator continuations, outside single-line
// declaration tables. Delimiter completion remains owned by the lossless
// hierarchy.
// Rules: rules/tooling/formatter.md — § 9(1)–(2), (8), § 29(2), (4).
func (d *Document) recordBindingExtent(node *ast.LetStatement, indexes map[concreteTokenKey]int) {
	if node.Name == nil || node.Value == nil {
		return
	}
	name, ok := indexes[keyForToken(node.Name.Token)]
	if !ok {
		return
	}
	d.bindingExtents = append(d.bindingExtents, d.newExtent(name, continuationExpressionTokenEnd(reflect.ValueOf(node.Value))))
}

// elementEndingAt returns the first element whose span ends at or after
// offset, or len(Elements) when none does.
func (d *Document) elementEndingAt(offset int) int {
	return sort.Search(len(d.Elements), func(i int) bool { return d.Elements[i].Span.End >= offset })
}
