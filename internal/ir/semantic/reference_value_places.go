package semantic

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// Places reached through a reference value that no holder names: the result of
// a call returning a reference, or of RawPtr.AsRef/AsRefMut. The reference is
// evaluated once and its referent, or a stored field or array element
// below it, is read or written in place.
//
// Rules:
//   - rules/memory/references.md — "Explicit whole-value dereference" (MD-063)
//   - rules/memory/raw_pointers.md — § 18A
//   - rules/foundations/operators.md — "Assignment evaluation order"

// referenceValuePath splits an expression into the reference value it starts
// from and the stored fields and array elements applied through it. An
// explicit `*value` names the whole referent.
// Rules: rules/memory/references.md — "Explicit whole-value dereference" (MD-063).
func (fb *functionBuilder) referenceValuePath(expr ast.Expression) (ast.Expression, []ast.Expression, bool) {
	analyzer := fb.owner.analyzer
	if prefix, ok := dereferenceOfValue(expr, analyzer); ok {
		return prefix.Right, nil, true
	}
	var steps []ast.Expression
	for {
		if access, read := analyzer.ResolvedPropertyAccessOf(expr); read && access.Kind == sema.PropertyRead {
			// The reference a getter returned (properties.md § 4).
			return expr, steps, access.PropertyType.Kind == sema.ReferenceType && len(steps) > 0
		}
		switch step := expr.(type) {
		case *ast.CallExpression:
			typ, ok := analyzer.ResolvedTypeOf(step)
			return step, steps, ok && typ.Kind == sema.ReferenceType && len(steps) > 0
		case *ast.PrefixExpression:
			prefix, ok := dereferenceOfValue(step, analyzer)
			if !ok {
				return nil, nil, false
			}
			return prefix.Right, steps, true
		case *ast.MemberExpression:
			if _, formed := analyzer.ResolvedRawReferenceConversionOf(step); formed {
				return step, steps, len(steps) > 0
			}
			if plan, ok := analyzer.ResolvedStructMemberOf(step); !ok || plan.Kind != sema.MemberStoredField {
				return nil, nil, false
			}
			steps = append([]ast.Expression{step}, steps...)
			expr = step.Object
		case *ast.IndexExpression:
			if _, dynamic := analyzer.ResolvedDynamicArrayIndexPlanOf(step); !dynamic {
				plan, ok := analyzer.ResolvedArrayIndexPlanOf(step)
				if !ok {
					return nil, nil, false
				}
				if _, fixed := sema.FixedArrayLength(plan.ArrayType); !fixed {
					return nil, nil, false
				}
			}
			steps = append([]ast.Expression{step}, steps...)
			expr = step.Left
		default:
			return nil, nil, false
		}
	}
}

// referenceValuePlace evaluates the reference value at the root of expr,
// validates and dereferences it once and forms the Place expr names, with its
// authority. handled is false when expr has no such root.
// Rules: rules/memory/references.md — "Explicit whole-value dereference" (MD-063).
func (fb *functionBuilder) referenceValuePlace(expr ast.Expression) (place builtValue, mutable, handled bool, err error) {
	root, steps, ok := fb.referenceValuePath(expr)
	if !ok {
		return builtValue{}, false, false, nil
	}
	place, mutable, err = fb.referenceValuePlaceFrom(root, steps, expressionToken(expr))
	return place, mutable, true, err
}

// referenceValuePlaceFrom is referenceValuePlace with its root and steps known.
// Rules: rules/memory/references.md — "Explicit whole-value dereference" (MD-063).
func (fb *functionBuilder) referenceValuePlaceFrom(root ast.Expression, steps []ast.Expression, token lexer.Token) (builtValue, bool, error) {
	reference, err := fb.buildExpr(root, 0)
	if err != nil {
		return builtValue{}, false, err
	}
	types := fb.owner.module.Types
	referent, isReference := referenceType(types, reference.typ)
	metadata, known := fb.valueReference(reference.id)
	if !isReference || !known {
		return builtValue{}, false, fb.unsupported("dereference of a reference value without lowered reference facts", token)
	}
	loc := location(token)
	guard, err := fb.validateReference(reference, metadata, loc)
	if err != nil {
		return builtValue{}, false, err
	}
	whole := types.Intern(Type{Kind: TypePlace, Element: referent.Element, Mutable: referent.Mutable})
	place := fb.placeResult(Operation{Kind: OpReferenceDerefPlace, Operands: []ValueID{reference.id}, Reference: metadata, ReferenceGuard: guard, Location: loc}, whole)
	if len(steps) == 0 {
		return place, referent.Mutable, nil
	}
	projections := make([]sema.PlaceProjection, len(steps))
	for index, step := range steps {
		if member, field := step.(*ast.MemberExpression); field {
			plan, _ := fb.owner.analyzer.ResolvedStructMemberOf(member)
			projections[index] = sema.PlaceProjection{Kind: sema.PlaceField, Name: plan.FieldName}
			continue
		}
		projections[index] = sema.PlaceProjection{Kind: sema.PlaceIndex, DynamicIndex: true}
	}
	place, err = fb.projectPlace(steps, projections, place, referent.Mutable, &PlaceMetadata{RootKind: PlaceRootDeref, AddressSpace: AddressSpaceOrdinary})
	return place, referent.Mutable, err
}

// readReferenceValuePlace copies a trivially copyable value out of the field or
// element expr names through a reference value.
// Rules: rules/memory/references.md — "Explicit whole-value dereference" (MD-063).
func (fb *functionBuilder) readReferenceValuePlace(expr ast.Expression) (builtValue, error) {
	place, _, handled, err := fb.referenceValuePlace(expr)
	if !handled {
		return builtValue{}, errNotReference
	}
	if err != nil {
		return builtValue{}, err
	}
	return fb.readTrivialPlace(place, expr)
}

// readTrivialPlace copies the trivially copyable value of a referent Place.
// Rules: rules/memory/references.md — "Explicit whole-value dereference" (MD-063).
func (fb *functionBuilder) readTrivialPlace(place builtValue, expr ast.Expression) (builtValue, error) {
	target, _ := placeType(fb.owner.module.Types, place.typ)
	if !fb.storageAllowed(target.Element) {
		return builtValue{}, fb.unsupported("non-copy-trivial read through a reference", expressionToken(expr))
	}
	return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: locationFromExpression(expr)}, target.Element), nil
}

// writeReferenceValuePlace lowers an assignment whose target is reached
// through a reference value: the target is evaluated once and first, a
// compound assignment reads that same Place, and the write follows the source.
// Rules: rules/foundations/operators.md — "Assignment evaluation order", "Compound assignment".
func (fb *functionBuilder) writeReferenceValuePlace(stmt *ast.AssignmentStatement) (bool, error) {
	root, steps, ok := fb.referenceValuePath(stmt.Target)
	if !ok {
		return false, nil
	}
	typ, ok := fb.referencedStepType(root, steps)
	if !ok {
		return true, fb.unsupported("assignment through a reference value without its referent type", stmt.Token)
	}
	place, mutable, _, err := fb.referenceValuePlace(stmt.Target)
	if err != nil {
		return true, err
	}
	return true, fb.writeReferent(stmt, place, mutable, fb.owner.triviallyDestructible(typ), typ)
}

// referencedStepType is the type of the referent of root, or of the last
// field or element step below it.
// Rules: rules/memory/references.md — "Explicit whole-value dereference" (MD-063).
func (fb *functionBuilder) referencedStepType(root ast.Expression, steps []ast.Expression) (sema.Type, bool) {
	if len(steps) == 0 {
		typ, ok := fb.owner.analyzer.ResolvedTypeOf(root)
		if !ok || typ.Kind != sema.ReferenceType || typ.Element == nil {
			return sema.Type{}, false
		}
		return *typ.Element, true
	}
	switch last := steps[len(steps)-1].(type) {
	case *ast.MemberExpression:
		plan, ok := fb.owner.analyzer.ResolvedStructMemberOf(last)
		return plan.MemberType, ok
	case *ast.IndexExpression:
		if plan, dynamic := fb.owner.analyzer.ResolvedDynamicArrayIndexPlanOf(last); dynamic {
			return plan.ElementType, true
		}
		plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(last)
		return plan.ElementType, ok
	}
	return sema.Type{}, false
}

// lowerReturnedPathReborrow borrows a field, an element or the whole referent
// of a reference a call or getter returned (`ref Pick(b).lines[i]`).
// Rules: rules/memory/borrowing.md — § 15.3;
// rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 46-48, 78.
func (fb *functionBuilder) lowerReturnedPathReborrow(reference *ast.RefExpression, plan sema.ResolvedReferencePlan, root ast.Expression, steps []ast.Expression) (builtValue, error) {
	place, mutable, err := fb.referenceValuePlaceFrom(root, steps, reference.Token)
	if err != nil {
		return builtValue{}, err
	}
	source, ok := fb.dereferencedSource(place.id)
	if !ok {
		return builtValue{}, fb.unsupported("borrow below a returned reference without its source", reference.Token)
	}
	metadata, _ := fb.valueReference(source.id)
	return fb.emitSubplaceReborrow(reference, plan, place, mutable, metadata)
}
