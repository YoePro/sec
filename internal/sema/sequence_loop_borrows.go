package sema

import "sec/internal/ast"

// ResolvedSequenceLoopBorrow is the borrow a `for ref` or `for ref mut` loop
// over a fixed array, slice or dynamic array takes of the current element.
// Source is the borrow of the whole iterated sequence that an ordinary
// element borrow is rooted in; it is unset when the sequence is no Place.
type ResolvedSequenceLoopBorrow struct {
	Element   ResolvedReferencePlan
	Source    ResolvedReferencePlan
	HasSource bool
}

// recordSequenceLoopBorrow publishes the element borrow of each iteration
// with the facts of `ref values[i]` for an unknown index i: the origin,
// authority and validity of the sequence. The borrow is iteration-local.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 6, 7, 16, 17
//   - rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 60–63
func (a *Analyzer) recordSequenceLoopBorrow(stmt *ast.ForStatement) {
	if a.summaryPass || len(stmt.Bindings) == 0 {
		return
	}
	binding := stmt.Bindings[len(stmt.Bindings)-1]
	if binding.Mode == ast.ForBindingValue || binding.Discard {
		return
	}
	element, ok := a.resolvePlace(&ast.IndexExpression{Token: binding.ModeToken, Left: stmt.Iterable, Index: &ast.Identifier{Token: binding.Token, Value: binding.Name}})
	if !ok {
		return
	}
	mutable := binding.Mode == ast.ForBindingRefMut
	plan := func(place Place) ResolvedReferencePlan {
		return ResolvedReferencePlan{
			Facts: a.referenceFactsForPlace(place, mutable, binding.ModeToken), Place: clonePlace(place),
			Reborrow: a.placeReachedThroughReference(place), Source: binding.ModeToken,
		}
	}
	result := ResolvedSequenceLoopBorrow{Element: plan(element)}
	if source, placed := a.resolvePlace(stmt.Iterable); placed {
		result.Source, result.HasSource = plan(source), true
	}
	if a.sequenceLoopBorrows == nil {
		a.sequenceLoopBorrows = map[*ast.ForStatement]ResolvedSequenceLoopBorrow{}
	}
	a.sequenceLoopBorrows[stmt] = result
}

// ResolvedSequenceLoopBorrowOf returns the element borrow of a `for ref` loop
// over a sequence.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 6, 7.
func (a *Analyzer) ResolvedSequenceLoopBorrowOf(stmt *ast.ForStatement) (ResolvedSequenceLoopBorrow, bool) {
	if a == nil || stmt == nil {
		return ResolvedSequenceLoopBorrow{}, false
	}
	borrow, ok := a.sequenceLoopBorrows[stmt]
	borrow.Element = cloneResolvedReferencePlan(borrow.Element)
	borrow.Source = cloneResolvedReferencePlan(borrow.Source)
	return borrow, ok
}
