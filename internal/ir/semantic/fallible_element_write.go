package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// fallibleElementWrite carries a `try values[index] = value` statement
// through the element-write lowering: its out-of-bounds edge is the typed
// IndexError failure, and with local handlers the write's success path
// rejoins the handlers through after, continuing at merge.
type fallibleElementWrite struct {
	stmt   *ast.TryAssignmentStatement
	target *ast.IndexExpression
	fact   sema.ResolvedTryAssignment
	after  *Block
	merge  *Block
	// failure is the shared out-of-bounds edge: every index of the
	// destination path branches to it.
	failure *Block
}

// lowerFallibleElementWrite lowers a fallible sequence element replacement
// (MD-124). A fixed-array element of a local root with a trivially
// replaceable element lowers through the ordinary guarded write with the
// typed failure edge; slices, owning dynamic arrays, lists and non-trivial
// replacement stay named fail-closed boundaries.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 126.17 (MD-124)
//   - rules/collections/collections.md — §§ 8.3–8.4
//   - rules/errors/errorhandling.md — § 23
func (fb *functionBuilder) lowerFallibleElementWrite(stmt *ast.TryAssignmentStatement, fact sema.ResolvedTryAssignment) (bool, error) {
	target, indexed := stmt.Assignment.Target.(*ast.IndexExpression)
	if !indexed || fact.ErrorType.Name != "IndexError" {
		return false, nil
	}
	if fact.Kind == sema.ResolvedTryAssignmentHandled && !lowerableTryPlan(fact.HandlerPlan) {
		return true, fb.unsupported("non-exhaustive fallible element replacement handler plan", stmt.Token)
	}
	write := &fallibleElementWrite{stmt: stmt, target: target, fact: fact}
	// The same dispatch order as the ordinary write in buildAssignment.
	// Slices and owning dynamic arrays replace trivial and owned elements,
	// by `=` or `<-`, through their guarded element Place.
	if plan, isSlice := fb.owner.slicePlans.indexes[target]; isSlice && fb.owner.maxPackage >= sliceLoweringPackage {
		return true, fb.withFallibleWrite(write, func() error { return fb.lowerSliceIndexWrite(stmt.Assignment, target, plan) })
	}
	if plan, isDynamic := fb.owner.analyzer.ResolvedDynamicArrayIndexPlanOf(target); isDynamic && fb.owner.lowersDynamicArrays() {
		return true, fb.withFallibleWrite(write, func() error { return fb.lowerDynamicArrayIndexWrite(stmt.Assignment, target, plan) })
	}
	// An element of a fixed array reached through a `ref mut` reference.
	if use, ok := fb.owner.referenceUseOf(target); ok && use.Kind == sema.ReferenceUseWrite && use.Facts.Checkable() && fb.owner.maxPackage >= referenceLoweringPackage {
		return true, fb.withFallibleWrite(write, func() error { return fb.lowerReferenceWrite(stmt.Assignment, use) })
	}
	// An element of a local array held in owned storage (an owned element
	// or a moved source) is replaced through its element Place.
	if handled, err := fb.assignOwnedElement(stmt.Assignment, target, write); handled {
		return true, err
	}
	// An element of a fixed-array field of the method receiver.
	if handled, err := fb.lowerReceiverElementWrite(stmt.Assignment, target, write); handled {
		return true, err
	}
	// A compound operator, or a value that may change the root.
	if handled, err := fb.assignThroughPlace(stmt.Assignment, write); handled {
		return true, err
	}
	if stmt.Assignment.Operator == "=" {
		if plan, isArray := fb.owner.analyzer.ResolvedArrayIndexPlanOf(target); isArray && fb.owner.maxPackage >= 14 && plan.Action == sema.ArrayTransferConstructDirect {
			if _, simple := target.Left.(*ast.Identifier); simple {
				if fb.localBindingRoot(target) {
					return true, fb.buildArrayIndexAssignment(stmt.Assignment, target, write)
				}
			} else if fb.localBindingRoot(target) {
				// A nested fixed-array or struct-field destination path.
				return true, fb.buildNestedAggregateAssignment(stmt.Assignment, write)
			}
		}
	}
	return true, fb.unsupported("fallible sequence element replacement of a list (MD-124; lists have no Semantic IR yet)", stmt.Token)
}

// fallibleElementFailure lowers the out-of-bounds edge in the current block:
// it materializes IndexError.OutOfBounds and either propagates it through the
// enclosing Result or enters the statement's local handlers. Nothing of the
// replacement has been evaluated on this edge.
// Rules: rules/compiler/semantic_ir.md — § 126.17; rules/errors/errorhandling.md — § 23.
func (fb *functionBuilder) fallibleElementFailure(write *fallibleElementWrite) error {
	if write.failure != nil {
		// A later index of the destination path materializes the same
		// IndexError.OutOfBounds and joins the shared edge.
		if _, err := fb.outOfBoundsError(write.fact.ErrorType, write.stmt.Token); err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: write.failure.ID}}, Location: location(write.stmt.Token)})
		fb.current = nil
		return nil
	}
	write.failure = fb.current
	stmt, fact := write.stmt, write.fact
	errorValue, err := fb.outOfBoundsError(fact.ErrorType, stmt.Token)
	if err != nil {
		return err
	}
	loc := location(stmt.Token)
	if fact.Kind == sema.ResolvedTryAssignmentHandled {
		voidType, err := fb.owner.internType(sema.Type{Name: "void", Kind: sema.VoidType})
		if err != nil {
			return err
		}
		failure := fb.current
		write.after = fb.newBlock()
		handlers := &ast.TryExpression{Token: stmt.Token, Handlers: stmt.Handlers}
		if _, err := fb.buildLocalTryHandlers(handlers, fact.HandlerPlan, write.after, builtValue{typ: voidType}, failure, errorValue); err != nil {
			return err
		}
		write.merge = fb.current
		return nil
	}
	if fact.TestBoundary {
		return fb.failAtTestBoundary(errorValue, Operation{Location: loc})
	}
	enclosing, err := fb.enclosingResult(fact.EnclosingResultType)
	if err != nil {
		return err
	}
	enclosingType, ok := fb.owner.module.Types.Lookup(enclosing)
	if !ok || enclosingType.Kind != TypeResult || enclosingType.Error != errorValue.typ {
		return fb.unsupported("fallible element replacement propagation with error widening", stmt.Token)
	}
	propagated := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{errorValue.id}, Location: loc}, enclosing)
	fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{propagated.id}, Location: loc})
	fb.current = nil
	return nil
}

// finishFallibleElementWrite joins a completed write with its local handlers.
// Rules: rules/errors/errorhandling.md — § 15 "Local try handlers".
func (fb *functionBuilder) finishFallibleElementWrite(write *fallibleElementWrite) {
	if write == nil || write.after == nil || fb.current == nil {
		return
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: write.after.ID}}, Location: location(write.stmt.Token)})
	fb.current = write.merge
}

// withFallibleWrite lowers one element write with write active, so the
// element Place of its target takes the typed failure edge, and then joins
// the write with its local handlers.
// Rules: rules/compiler/semantic_ir.md — § 126.17.
func (fb *functionBuilder) withFallibleWrite(write *fallibleElementWrite, lower func() error) error {
	previous := fb.fallibleWrite
	fb.fallibleWrite = write
	err := lower()
	fb.fallibleWrite = previous
	if err != nil {
		return err
	}
	fb.finishFallibleElementWrite(write)
	return nil
}

// fallibleWriteOf returns the active fallible element replacement whose
// target is index, if any.
// Rules: rules/compiler/semantic_ir.md — § 126.17.
func (fb *functionBuilder) fallibleWriteOf(index *ast.IndexExpression) *fallibleElementWrite {
	if fb.fallibleWrite != nil && fb.fallibleWrite.target == index {
		return fb.fallibleWrite
	}
	return nil
}

// localBindingRoot reports a destination path rooted at a local binding of
// the function being built (not `self` or another receiver-only root).
// Rules: rules/compiler/semantic_ir.md — § 126.17.
func (fb *functionBuilder) localBindingRoot(target ast.Expression) bool {
	for {
		switch step := target.(type) {
		case *ast.IndexExpression:
			target = step.Left
		case *ast.MemberExpression:
			target = step.Object
		case *ast.Identifier:
			fact, ok := fb.owner.analyzer.ResolvedBindingOf(step)
			if !ok {
				return false
			}
			_, bound := fb.bindings[fact.ID]
			return bound
		default:
			return false
		}
	}
}
