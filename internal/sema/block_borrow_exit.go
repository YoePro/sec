package sema

import (
	"fmt"
	"slices"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// checkBorrowsOutliveBlock rejects a borrow of storage that ends with block
// when its holder is declared outside and is still required after it. The
// innermost statement frame must be the frame of block.
// Rules: rules/memory/borrowing.md — §§ 8.1(7), (9), 14; rules/memory/lifetime_analysis.md — §§ 1–4, 16.3(1);
// rules/memory/references.md — § 7.
func (a *Analyzer) checkBorrowsOutliveBlock(block *ast.BlockStatement, declaredBefore map[string]bool) {
	if len(a.statementFrames) < 2 {
		return
	}
	a.endScopedArenas(declaredBefore)
	if a.summaryPass || len(a.borrows) == 0 {
		return
	}
	ending := map[string]bool{}
	for name := range a.symbols.all() {
		if !declaredBefore[name] {
			ending[name] = true
		}
	}
	enclosing := a.statementFrames[len(a.statementFrames)-2]
	if enclosing.index < len(enclosing.block.Statements) {
		if loop, ok := enclosing.block.Statements[enclosing.index].(*ast.ForStatement); ok && loop.Body == block {
			for _, binding := range loop.Bindings {
				if !binding.Discard && binding.Mode == ast.ForBindingValue {
					ending[binding.Name] = true
				}
			}
		}
	}
	frame := &a.statementFrames[len(a.statementFrames)-1]
	index := frame.index
	frame.index = len(frame.block.Statements)
	a.afterBlockQuery = true
	defer func() { frame.index, a.afterBlockQuery = index, false }()

	roots := make([]string, 0, len(a.borrows))
	for root := range a.borrows {
		if symbol, known := a.symbols.lookup(root); known && ending[root] && symbol.Local && !typeCarriesReferenceOrigin(symbol.Type) {
			roots = append(roots, root)
		}
	}
	slices.Sort(roots)
	for _, root := range roots {
		reported := map[string]bool{}
		for _, record := range a.borrows[root] {
			if ending[record.Holder] || reported[record.Holder] || placeHasDereference(record.Place) {
				continue
			}
			holder, known := a.symbols.lookup(record.Holder)
			if !known || !holder.Local || endsBorrowAtLastUse(holder.Type) && !a.holderUsedLater(record.Holder, holder.ScopeDepth) {
				continue
			}
			reported[record.Holder] = true
			a.addErrorAtTokenWithMetadata(record.Token, diagnostics.EscapeOuterPlace,
				fmt.Sprintf("%s ends with the block that declares it, but %s is used after that block. Declare %s before the block, or store an owned value in %s.", root, record.Holder, root, record.Holder),
				"reference to %s stored in %s outlives %s", root, record.Holder, root)
		}
	}
}

// loopReassignsFirst reports a loop whose next iteration gives name a new
// value before it reads the old one.
// Rules: rules/memory/borrowing.md — §§ 8.1(9), 18(4).
func (a *Analyzer) loopReassignsFirst(statement ast.Statement, name string) bool {
	var body *ast.BlockStatement
	switch loop := statement.(type) {
	case *ast.WhileStatement:
		if a.identifierUseOf(loop.Condition).names[name] {
			return false
		}
		body = loop.Body
	case *ast.ForStatement:
		body = loop.Body
	}
	if body == nil {
		return false
	}
	for _, statement := range body.Statements {
		if assignment, ok := statement.(*ast.AssignmentStatement); ok && assignment.Operator == "=" {
			if target, plain := assignment.Target.(*ast.Identifier); plain && target.Value == name {
				return !a.identifierUseOf(assignment.Value).names[name]
			}
		}
		if a.identifierUseOf(statement).names[name] {
			return false
		}
	}
	return true
}
