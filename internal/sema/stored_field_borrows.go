package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// storeInAggregate records what a replaced field or element of a local
// aggregate now refers to. The aggregate becomes the holder of the borrows the
// new value carries, as if it had been constructed with them, and the borrows
// that only the replaced value kept end.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 8.1(7), 8.2, 12-14
//   - rules/memory/lifetime_analysis.md — §§ 11, 14
func (a *Analyzer) storeInAggregate(target, value ast.Expression) {
	root, rooted := borrowRootName(target)
	symbol, known := a.symbols.lookup(root)
	holds := rooted && known && symbol.Local && !typeCarriesReferenceOrigin(symbol.Type)
	var before map[string]bool
	if holds {
		before = a.holderOriginRoots(root, symbol)
	}
	a.updateContainedOriginsForAssignment(target, value)
	if !holds {
		return
	}
	if len(before) > 0 && plainAggregate(symbol.Type, map[string]bool{}) {
		after := a.holderOriginRoots(root, symbol)
		if _, tracked := a.localRefContainers[root]; after != nil || !tracked {
			a.endReplacedBorrows(root, before, after)
		}
	}
	if stored, ok := a.expressionTypes[value]; ok && !typeContainsReference(stored, map[string]bool{}) && !typeContainsFunction(stored, map[string]bool{}) {
		return
	}
	a.bindBorrowHoldersFromExpression(value, root)
}

// endReplacedBorrows ends the borrows of holder on storage that nothing in it
// refers to any more.
// Rules: rules/memory/borrowing.md — § 8.1(7).
func (a *Analyzer) endReplacedBorrows(holder string, before, after map[string]bool) {
	for root := range before {
		if after[root] {
			continue
		}
		records := a.borrows[root][:0:0]
		for _, record := range a.borrows[root] {
			if record.Holder != holder {
				records = append(records, record)
			}
		}
		if len(records) == 0 {
			delete(a.borrows, root)
		} else {
			a.borrows[root] = records
		}
	}
}

// storeInCollection treats an inserted value that carries references like a
// stored element: a local collection holds its borrows, and a collection that
// outlives the invocation accepts only references that outlive it too. It
// reports a rejected insertion.
// Rules: rules/memory/borrowing.md — §§ 12-14; rules/memory/references.md — §§ 7, 10;
// rules/collections/collections.md — §§ 6.7, 8.4.
func (a *Analyzer) storeInCollection(call *ast.CallExpression) bool {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil || len(call.Arguments) == 0 {
		return false
	}
	switch member.Property.Value {
	case "Append", "Insert", "Add":
	default:
		return false
	}
	for _, value := range call.Arguments {
		carries := typeContainsReference(a.expressionTypes[value], map[string]bool{})
		if !carries && !typeContainsFunction(a.expressionTypes[value], map[string]bool{}) {
			continue
		}
		if destination, resolved := a.resolvePlace(member.Object); resolved && a.externallyReachable(destination) {
			if name, origin, local := a.localReferenceOriginInExpression(value); local {
				if name == "" {
					name = "local value"
				}
				a.recordOuterPlaceEscapeFact(value, name, origin)
				a.reportEscapeAssignmentDiagnostic(member.Object, value, origin, diagnostics.EscapeOuterPlace, "cannot store reference to local variable %s into %s", name, destination.String())
				return true
			}
			if a.checkStoredReferences(member.Object, value, destination) {
				return true
			}
			continue
		}
		root, path, known := a.aggregateAccessPath(member.Object)
		symbol, declared := a.symbols.lookup(root)
		if !known || !declared || !symbol.Local || typeCarriesReferenceOrigin(symbol.Type) {
			continue
		}
		if carries {
			a.storeContainedOrigins(root, path+"[*]", value)
		}
		a.bindBorrowHoldersFromExpression(value, root)
	}
	return false
}

// keepMovedBorrows remembers the borrows of a holder whose value is moved, so
// the destination that receives the value can take them over.
// Rules: rules/memory/borrowing.md — §§ 8.1(7), 12-14; rules/memory/copy_move.md — § 10.
func (a *Analyzer) keepMovedBorrows(holder string) {
	delete(a.movedBorrows, holder)
	for _, records := range a.borrows {
		for _, record := range records {
			if record.Holder != holder {
				continue
			}
			if a.movedBorrows == nil {
				a.movedBorrows = map[string][]borrowRecord{}
			}
			a.movedBorrows[holder] = append(a.movedBorrows[holder], record)
		}
	}
}

// shareAggregateBorrows makes to a holder of what the aggregate or closure in
// from borrows: a copy keeps the same borrows and a move takes them over.
// Rules: rules/memory/borrowing.md — §§ 8.1(7), 12-14; rules/memory/copy_move.md — § 10.
func (a *Analyzer) shareAggregateBorrows(from, to string) {
	var shared []borrowRecord
	for _, records := range a.borrows {
		for _, record := range records {
			if record.Holder == from {
				shared = append(shared, record)
			}
		}
	}
	if _, moved := a.moved[from]; moved && len(shared) == 0 {
		shared = a.movedBorrows[from]
	} else if moved {
		a.dropBorrowsHeldBy(from)
	}
	for _, record := range shared {
		record.Holder = to
		a.borrows[record.Root] = append(a.borrows[record.Root], record)
	}
}
