package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/sema"
)

// belowElement reports a path of stored fields and indexes that continues
// below an element of a sequence held by a binding: `points[i].X`,
// `grid[i][j]`, `bags[i].items`. Such a path is observed or written through
// its Place; the element itself is never copied out.
// Rules: rules/collections/collections.md — §§ 8.1-8.3.
func belowElement(expr ast.Expression) bool {
	for indexed := false; ; {
		switch step := expr.(type) {
		case *ast.MemberExpression:
			expr = step.Object
		case *ast.IndexExpression:
			expr, indexed = step.Left, true
		case *ast.Identifier:
			return indexed
		default:
			return false
		}
	}
}

// throughDynamicElement reports whether a path passes through an element of
// an owning dynamic array.
// Rules: rules/collections/collections.md — §§ 8.1-8.3.
func (fb *functionBuilder) throughDynamicElement(expr ast.Expression) bool {
	if !fb.owner.lowersDynamicArrays() || !belowElement(expr) {
		return false
	}
	for {
		switch step := expr.(type) {
		case *ast.MemberExpression:
			expr = step.Object
		case *ast.IndexExpression:
			if _, dynamic := fb.owner.analyzer.ResolvedDynamicArrayIndexPlanOf(step); dynamic {
				return true
			}
			expr = step.Left
		default:
			return false
		}
	}
}

// valueRoot reports a path rooted at a binding that holds its value, not a
// reference to it; a path through a reference has its own reads.
// Rules: rules/memory/reference_model.md — "reference-mediated Place access".
func (fb *functionBuilder) valueRoot(expr ast.Expression) bool {
	root, ok := fb.elementPathRoot(expr).(*ast.Identifier)
	if !ok {
		return false
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(root)
	if !ok {
		return fb.owningStatic(root)
	}
	bound, ok := fb.bindings[fact.ID]
	return ok && fact.Type.Kind != sema.ReferenceType && bound.typ != 0
}

// elementChainPlace is the Place of a path rooted at a binding or a static
// with owned parts: its stored
// fields and guarded fixed or dynamic array elements in source order, each
// index evaluated and checked once, with the root's authority.
// Rules: rules/collections/collections.md — §§ 8.1-8.3;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 40-43, 74-79.
func (fb *functionBuilder) elementChainPlace(expr ast.Expression) (builtValue, error) {
	if place, fresh := fb.owner.analyzer.TemporaryElementRootOf(expr); fresh {
		return fb.temporaryPathPlace(expr, place)
	}
	switch step := fb.pathStep(expr).(type) {
	case *ast.Identifier:
		if fb.owningStatic(step) {
			return fb.staticPlaceOf(step)
		}
		return fb.dynamicArrayBindingPlace(step)
	case *ast.MemberExpression:
		base, err := fb.elementChainPlace(step.Object)
		if err != nil {
			return builtValue{}, err
		}
		fb.tracePlace(step.Object, tracedPlace{place: base})
		field, resolved := fb.owner.analyzer.ResolvedStructMemberOf(step)
		if !resolved || field.Kind != sema.MemberStoredField {
			return builtValue{}, fb.unsupported("element path through a non-stored member", step.Token)
		}
		fieldType, err := fb.owner.internType(field.MemberType)
		if err != nil {
			return builtValue{}, err
		}
		baseType, _ := fb.owner.module.Types.Lookup(base.typ)
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fieldType, Mutable: baseType.Mutable})
		return fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{base.id}, StructField: StructFieldID(field.FieldID), Location: location(step.Token)}, placeType), nil
	case *ast.IndexExpression:
		if plan, dynamic := fb.owner.analyzer.ResolvedDynamicArrayIndexPlanOf(step); dynamic {
			return fb.lowerDynamicArrayElementPlace(step, plan)
		}
		plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(step)
		if !ok {
			return builtValue{}, fb.unsupported("element path without a resolved array index", step.Token)
		}
		if _, fixed := sema.FixedArrayLength(plan.ArrayType); !fixed {
			return builtValue{}, fb.unsupported("element path through a non-array sequence", step.Token)
		}
		array, err := fb.elementChainPlace(step.Left)
		if err != nil {
			return builtValue{}, err
		}
		fb.tracePlace(step.Left, tracedPlace{place: array})
		return fb.guardedArrayElement(step, array, plan, fb.fallibleWriteOf(step))
	}
	return builtValue{}, fb.unsupported("element path below a non-binding root", expressionToken(expr))
}

// freshElementRoot reports whether a path passes through an array element of a
// fresh owned value, which lives to the end of its full expression.
// Rules: rules/memory/destruction.md — § 8(7).
func (fb *functionBuilder) freshElementRoot(expr ast.Expression) bool {
	for {
		if _, fresh := fb.owner.analyzer.TemporaryElementRootOf(expr); fresh {
			return true
		}
		switch step := expr.(type) {
		case *ast.MemberExpression:
			expr = step.Object
		case *ast.IndexExpression:
			expr = step.Left
		default:
			return false
		}
	}
}

// readBelowElement reads a trivially copyable field below an owned element
// (`bags[i].id`) through its Place, so the element is neither moved nor
// copied. A trivially copyable element keeps its whole-value read.
// Rules: rules/collections/collections.md — § 8.1; rules/memory/copy_move.md — §§ 3-5.
func (fb *functionBuilder) readBelowElement(expr *ast.MemberExpression, typeID TypeID) (builtValue, bool, error) {
	if !fb.owner.lowersOwnership() || !fb.freshElementRoot(expr.Object) && (!belowElement(expr.Object) || !fb.valueRoot(expr.Object)) {
		return builtValue{}, false, nil
	}
	object, typed := fb.owner.analyzer.ResolvedTypeOf(expr.Object)
	if !typed || fb.owner.concreteTriviallyCopyable(object) {
		return builtValue{}, false, nil
	}
	place, err := fb.elementChainPlace(expr)
	if err != nil {
		return builtValue{}, true, err
	}
	return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: location(expr.Token)}, typeID), true, nil
}

// assignBelowElement writes a field or fixed-array element below an element
// of an owning dynamic array (`points[i].X = v`, `lines[i].marks[j] += v`)
// through its guarded Place. An element of the array itself has its own
// write. It reports false for any other target.
// Rules: rules/collections/collections.md — §§ 8.3-8.4;
// rules/foundations/operators.md — "Assignment evaluation order", "Compound assignment".
func (fb *functionBuilder) assignBelowElement(stmt *ast.AssignmentStatement) (bool, error) {
	var leaf sema.Type
	switch target := stmt.Target.(type) {
	case *ast.MemberExpression:
		field, resolved := fb.owner.analyzer.ResolvedStructMemberOf(target)
		if !resolved || field.Kind != sema.MemberStoredField {
			return false, nil
		}
		leaf = field.MemberType
	case *ast.IndexExpression:
		plan, resolved := fb.owner.analyzer.ResolvedArrayIndexPlanOf(target)
		if !resolved {
			return false, nil
		}
		leaf = plan.ElementType
	default:
		return false, nil
	}
	if !fb.throughDynamicElement(stmt.Target) {
		return false, nil
	}
	place, err := fb.elementChainPlace(stmt.Target)
	if err != nil {
		return true, err
	}
	return true, fb.writeElementPlace(stmt, place, leaf)
}

// writeElementPlace evaluates the right side after its guarded destination
// Place was formed and writes a trivial value with place.write, reading the
// same Place once for a compound operator, or replaces an owned one with
// own.replace-place, which destroys the old value exactly once.
// Rules: rules/collections/collections.md — §§ 8.3-8.4; rules/memory/destruction.md — § 13;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 42, 74-76.
func (fb *functionBuilder) writeElementPlace(stmt *ast.AssignmentStatement, place builtValue, element sema.Type) error {
	typ, _ := fb.owner.module.Types.Lookup(place.typ)
	if !typ.Mutable {
		return fmt.Errorf("dynamic-array element write through a read-only owner Place")
	}
	if !fb.owner.triviallyDestructible(element) || fb.owner.copyClassificationOf(element) != sema.CopyTrivial {
		if stmt.Operator != "=" && stmt.Operator != "<-" {
			return fb.unsupported("compound assignment of a non-trivial dynamic-array element", stmt.Token)
		}
		return fb.replaceOwnedElementPlace(stmt, place, typ.Element, element)
	}
	if !package14TrivialValue(fb.owner.module, typ.Element) {
		return fb.unsupported("dynamic-array element replacement outside the trivial value surface", stmt.Token)
	}
	var value builtValue
	var err error
	if stmt.Operator == "=" {
		value, err = fb.buildExpr(stmt.Value, typ.Element)
	} else {
		resolved, ok := fb.owner.analyzer.ResolvedCompoundAssignmentOf(stmt)
		if !ok {
			return fb.unsupported("dynamic-array compound assignment without a resolved integer operator", stmt.Token)
		}
		current := fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: location(stmt.Token)}, typ.Element)
		value, err = fb.buildCompoundValue(stmt, resolved, current)
	}
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpPlaceWrite, Operands: []ValueID{place.id, value.id}, Location: location(stmt.Token)})
	return nil
}

// dynamicElementOwner is the published owner of an indexed owning array, with
// the domain its elements depend on: its own backing, or that of the nearest
// owner enclosing one reached through a runtime index.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 24, 74-79.
func (fb *functionBuilder) dynamicElementOwner(expr *ast.IndexExpression, plan sema.ResolvedDynamicArrayIndexPlan) (sema.DynamicArrayOwner, bool) {
	if plan.Owner != nil && plan.Owner.AccessDomain != 0 {
		return *plan.Owner, true
	}
	for outer := expr.Left; ; {
		switch step := outer.(type) {
		case *ast.MemberExpression:
			outer = step.Object
		case *ast.IndexExpression:
			if enclosing, dynamic := fb.owner.analyzer.ResolvedDynamicArrayIndexPlanOf(step); dynamic && enclosing.Owner != nil && enclosing.Owner.AccessDomain != 0 {
				return *enclosing.Owner, true
			}
			outer = step.Left
		default:
			return sema.DynamicArrayOwner{}, false
		}
	}
}
