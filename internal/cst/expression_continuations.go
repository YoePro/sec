package cst

import (
	"reflect"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// ExpressionContinuation connects the first concrete element of a continuation
// line to its parser-owned return/if keyword. Delimiter nesting is resolved here,
// so consumers need not reconstruct expressions from line spellings.
// Rules: rules/tooling/formatter.md — §5, §6(3), §9(15).
type ExpressionContinuation struct{ Keyword, Element int }

// elementExtent connects an anchor element to the last element of the
// expression it governs, located through the expression's final real token
// (Last is -1 when the expression has none, len(Elements) when that token is
// not on the tape). Trim is how many bytes before the end of Last the token
// ends; it is unchanged by whitespace edits.
type elementExtent struct{ Anchor, Last, Trim int }

// end returns the byte offset at which the extent's final real token ends,
// or 0 when the expression has none.
func (d *Document) extentEnd(extent elementExtent) int {
	if extent.Last < 0 || extent.Last >= len(d.Elements) {
		return 0
	}
	return d.Elements[extent.Last].Span.End - extent.Trim
}

// newExtent locates the element holding the token end offset.
func (d *Document) newExtent(anchor, end int) elementExtent {
	last := d.elementEndingAt(end)
	trim := 0
	if last < len(d.Elements) {
		trim = d.Elements[last].Span.End - end
	}
	return elementExtent{Anchor: anchor, Last: last, Trim: trim}
}

// recordExpressionContinuation records the keyword or operator element and the
// syntax end of one return/if/let/assignment/assert continuation or impl
// `implements` list;
// applyLineFacts derives the continuations from it.
// Rules: rules/tooling/formatter.md — §6(3), §9(15), §11(3), §25.
func (d *Document) recordExpressionContinuation(anchor lexer.Token, expression any, indexes map[concreteTokenKey]int) {
	keyword, ok := indexes[keyForToken(anchor)]
	if !ok || expression == nil {
		return
	}
	extent := elementExtent{Anchor: keyword, Last: -1}
	if end := continuationExpressionTokenEnd(reflect.ValueOf(expression)); end > 0 {
		extent = d.newExtent(keyword, end)
	}
	d.continuationAnchors = append(d.continuationAnchors, extent)
}

// applyLineFacts derives the facts that depend on physical lines from the
// recorded index-based extents and the current element positions: the
// BindingMultiline role and the expression continuations. Parse derives them
// once; Rebase derives them again for new whitespace.
// Rules: rules/tooling/formatter.md — §6(3), §9(1)–(2), §9(15), §11(3), §25.
func (d *Document) applyLineFacts() {
	for _, extent := range d.bindingExtents {
		multiline := extent.Last < len(d.Elements) && d.Elements[extent.Last].Token.Line > d.Elements[extent.Anchor].Token.Line
		element := &d.Elements[extent.Anchor]
		if multiline != element.HasRole(BindingMultiline) {
			roles := []Role{}
			for _, role := range element.Roles {
				if role != BindingMultiline {
					roles = append(roles, role)
				}
			}
			if multiline {
				roles = append(roles, BindingMultiline)
			}
			element.Roles = roles
		}
	}
	d.ExpressionContinuations = nil
	for _, extent := range d.continuationAnchors {
		d.applyExpressionContinuations(extent)
	}
}

// applyExpressionContinuations records inline-start return/if/let/assignment
// continuations outside groups opened on the anchor line (or on a line that
// is itself inside such a group), or within groups opened by a later
// continuation. Existing delimiter indentation is thereby counted only once.
// Rules: rules/tooling/formatter.md — §6(3), §9(15), §11(3), §25.
func (d *Document) applyExpressionContinuations(extent elementExtent) {
	keyword := extent.Anchor
	anchor := d.Elements[keyword].Token
	end := d.extentEnd(extent)
	first := keyword + 1
	for first < len(d.Elements) && (d.Elements[first].Kind == Whitespace || d.Elements[first].Kind == Comment) {
		first++
	}
	if first == len(d.Elements) || d.Elements[first].Kind != Token || d.Elements[first].Token.Line != anchor.Line {
		return
	}
	// AST expressions do not all retain their real closing delimiters. The
	// lossless hierarchy supplies them, excluding enclosing statement blocks.
	last := first
	for _, group := range d.Groups {
		if group.Close >= 0 && group.Open >= first && d.Elements[group.Open].Span.Start < end && d.Elements[group.Close].Span.End > end {
			end = d.Elements[group.Close].Span.End
		}
	}
	for last+1 < len(d.Elements) && d.Elements[last+1].Span.Start < end {
		last++
	}
	line := anchor.Line
	// A line inside a group opened on the anchor line, or on a line that is
	// itself not a continuation (for example `) int {` closing such a group),
	// keeps the indentation of its own delimiter or block nesting.
	inherited := map[int]bool{anchor.Line: true}
	for index := first; index <= last; index++ {
		element := d.Elements[index]
		if element.Kind != Token && element.Kind != Comment {
			continue
		}
		startsLine := element.Token.Line > line
		endLine, _ := element.Token.EndPosition()
		if endLine > line {
			line = endLine
		}
		if !startsLine {
			continue
		}
		outer := -1
		for g, group := range d.Groups {
			if group.Open >= first && group.Open <= index && group.Close >= index && (outer < 0 || group.Open < d.Groups[outer].Open) {
				outer = g
			}
		}
		if outer >= 0 && inherited[d.Elements[d.Groups[outer].Open].Token.Line] {
			inherited[element.Token.Line] = true
			continue
		}
		d.ExpressionContinuations = append(d.ExpressionContinuations, ExpressionContinuation{keyword, index})
	}
}

// continuationExpressionTokenEnd finds the final real AST-owned token in an expression;
// delimiter completion remains owned by the lossless CST hierarchy.
// Rules: rules/tooling/formatter.md — §5(2–6), §6(3).
func continuationExpressionTokenEnd(value reflect.Value) int {
	if !value.IsValid() {
		return 0
	}
	if value.Type() == reflect.TypeOf(lexer.Token{}) {
		return value.Interface().(lexer.Token).ByteEnd
	}
	end := 0
	visit := func(child reflect.Value) {
		if next := continuationExpressionTokenEnd(child); next > end {
			end = next
		}
	}
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !value.IsNil() {
			visit(value.Elem())
		}
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			if value.Type().Field(i).IsExported() {
				visit(value.Field(i))
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			visit(value.Index(i))
		}
	}
	return end
}

// valueOperator returns the assignment or initialization operator token
// (`:=`, `:<-`, `=`, `<-` or a compound `op=`) that directly precedes the first
// real token of a statement's value, or a zero token when the value starts
// differently (for example inside a grouping delimiter the AST does not
// retain), so only an operator-anchored value gets continuation relations.
// Rules: rules/tooling/formatter.md — § 6(3), § 6(7).
func (d *Document) valueOperator(value ast.Expression, indexes map[concreteTokenKey]int) lexer.Token {
	start := continuationExpressionTokenStart(reflect.ValueOf(value))
	if start < 0 {
		return lexer.Token{}
	}
	for index := len(d.Elements) - 1; index >= 0; index-- {
		element := d.Elements[index]
		if element.Kind != Token || element.Span.Start >= start {
			continue
		}
		switch typ := element.Token.Type; {
		case typ == lexer.DECLARE || typ == lexer.MOVE_DECLARE || typ == lexer.ASSIGN || typ == lexer.MOVE_ASSIGN || strings.HasSuffix(string(typ), "_ASSIGN"):
			if _, known := indexes[keyForToken(element.Token)]; known {
				return element.Token
			}
		}
		return lexer.Token{}
	}
	return lexer.Token{}
}

// continuationExpressionTokenStart finds the first real AST-owned token of an
// expression, or -1 when it has none.
// Rules: rules/tooling/formatter.md — §5(2–6), §6(3).
func continuationExpressionTokenStart(value reflect.Value) int {
	if !value.IsValid() {
		return -1
	}
	if value.Type() == reflect.TypeOf(lexer.Token{}) {
		token := value.Interface().(lexer.Token)
		if token.Type == "" || token.ByteEnd <= token.ByteStart {
			return -1
		}
		return token.ByteStart
	}
	start := -1
	visit := func(child reflect.Value) {
		if next := continuationExpressionTokenStart(child); next >= 0 && (start < 0 || next < start) {
			start = next
		}
	}
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !value.IsNil() {
			visit(value.Elem())
		}
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			if value.Type().Field(i).IsExported() {
				visit(value.Field(i))
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			visit(value.Index(i))
		}
	}
	return start
}
