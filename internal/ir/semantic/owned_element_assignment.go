package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// assignOwnedElement replaces an element reached through a fixed-array path
// rooted at a local held in owned storage (`slots[i]`, `grid[i][j]`,
// `holder.tokens[i]`), by `=` or `<-`. It reports false for other roots.
// Rules: rules/collections/collections.md — §§ 8.3–8.4; rules/memory/destruction.md — §§ 4, 13.
func (fb *functionBuilder) assignOwnedElement(stmt *ast.AssignmentStatement, target *ast.IndexExpression, fallible *fallibleElementWrite) (bool, error) {
	if !fb.owner.lowersOwnership() || stmt.Operator != "=" && stmt.Operator != "<-" {
		return false, nil
	}
	root := fb.elementPathRoot(target)
	if _, stored := fb.ownedStorageOf(root); !stored && !fb.owningStatic(root) {
		return false, nil
	}
	return true, fb.writeElementPath(stmt, target, fallible)
}

// owningStatic reports a root that names static storage with owned parts. Such
// storage is always initialized, so a write to it replaces the old value.
// Rules: rules/declarations/static.md — §§ 5A(1), 5A(4).
func (fb *functionBuilder) owningStatic(root ast.Expression) bool {
	name, ok := root.(*ast.Identifier)
	if !ok || !fb.owner.lowersOwnership() {
		return false
	}
	static, isStatic, err := fb.staticOfIdentifier(name)
	return isStatic && err == nil && !trivialDestruction(fb.owner.module, static.Type)
}

// replaceStatic replaces a whole static with owned parts, by `=` or `<-`, and
// destroys its old value. It reports false for any other target.
// Rules: rules/declarations/static.md — § 5A(4); rules/memory/destruction.md — § 13.
func (fb *functionBuilder) replaceStatic(stmt *ast.AssignmentStatement) (bool, error) {
	name, named := fb.staticTargetName(stmt.Target)
	if !named || stmt.Operator != "=" && stmt.Operator != "<-" || !fb.owningStatic(name) {
		return false, nil
	}
	declared, _ := fb.owner.analyzer.ResolvedStaticOf(name)
	static, _, err := fb.staticInstanceOf(name, declared)
	if err != nil {
		return true, err
	}
	place, err := fb.staticPlaceOf(name)
	if err != nil {
		return true, err
	}
	target, _ := fb.owner.module.Types.Lookup(place.typ)
	return true, fb.replaceOwnedElementPlace(stmt, place, target.Element, static.Type)
}

// assignStaticField replaces a stored field on a path from static storage with
// owned parts. It reports false for any other target.
// Rules: rules/declarations/static.md — § 5A(4);
// rules/foundations/operators.md — "Assignment evaluation order".
func (fb *functionBuilder) assignStaticField(stmt *ast.AssignmentStatement, target *ast.MemberExpression) (bool, error) {
	field, ok := fb.owner.analyzer.ResolvedStructMemberOf(target)
	if !ok || field.Kind != sema.MemberStoredField || !fb.owningStatic(fb.elementPathRoot(target)) {
		return false, nil
	}
	return true, fb.writeElementPath(stmt, target, nil)
}

// lowerReceiverElementWrite replaces an element reached through a fixed-array
// path rooted at a field of the method receiver (`self.items[i]`,
// `self.grid[i][j]`, `items[i]`). It reports false for other roots.
// Rules: rules/collections/collections.md — §§ 8.3–8.4; rules/declarations/functions.md — § 22.
func (fb *functionBuilder) lowerReceiverElementWrite(stmt *ast.AssignmentStatement, target *ast.IndexExpression, fallible *fallibleElementWrite) (bool, error) {
	if fb.owner.maxPackage < referenceLoweringPackage || stmt.Operator != "=" && stmt.Operator != "<-" {
		return false, nil
	}
	if _, _, rooted, _ := fb.receiverFieldPath(elementPathBase(target)); !rooted {
		return false, nil
	}
	return true, fb.writeElementPath(stmt, target, fallible)
}

// elementPathBase strips the index steps of an element path down to the
// field path or identifier they index.
// Rules: rules/collections/collections.md — § 8.3.
func elementPathBase(expr ast.Expression) ast.Expression {
	for {
		index, ok := expr.(*ast.IndexExpression)
		if !ok {
			return expr
		}
		expr = index.Left
	}
}

// elementPathRoot is the root identifier of an element path, or nil.
// Rules: rules/collections/collections.md — § 8.3.
func (fb *functionBuilder) elementPathRoot(expr ast.Expression) ast.Expression {
	for {
		switch step := fb.pathStep(expr).(type) {
		case *ast.IndexExpression:
			expr = step.Left
		case *ast.MemberExpression:
			expr = step.Object
		case *ast.Identifier:
			return step
		default:
			return nil
		}
	}
}

// writeElementPath forms the destination Place of an element or field path in
// evaluation order (each index evaluated once and checked: a failed ordinary
// check panics, a failed fallible check takes the typed IndexError edge),
// then evaluates the replacement and writes a trivial element with
// place.write or replaces an owned one with own.replace-place.
// Rules: rules/collections/collections.md — §§ 8.3–8.4; rules/foundations/operators.md — "Assignment evaluation order".
func (fb *functionBuilder) writeElementPath(stmt *ast.AssignmentStatement, target ast.Expression, fallible *fallibleElementWrite) error {
	place, element, err := fb.elementPathPlace(target, fallible)
	if err != nil {
		return err
	}
	elementType, err := fb.owner.internType(element)
	if err != nil {
		return err
	}
	if fb.owner.triviallyDestructible(element) && fb.owner.copyClassificationOf(element) == sema.CopyTrivial {
		value, err := fb.buildExpr(stmt.Value, elementType)
		if err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpPlaceWrite, Operands: []ValueID{place.id, value.id}, Location: location(stmt.Token)})
	} else if err := fb.replaceOwnedElementPlace(stmt, place, elementType, element); err != nil {
		return err
	}
	fb.finishFallibleElementWrite(fallible)
	return nil
}

// elementPathPlace builds the mutable Place of one path step: the owned
// storage root, the projected receiver field path, a stored struct field or a
// guarded fixed-array element.
// Rules: rules/collections/collections.md — § 8.3; rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 13, 64.
func (fb *functionBuilder) elementPathPlace(expr ast.Expression, fallible *fallibleElementWrite) (builtValue, sema.Type, error) {
	if plans, steps, rooted, ok := fb.receiverFieldPath(expr); rooted {
		if !ok {
			return builtValue{}, sema.Type{}, fb.unsupported("element path through an unresolved receiver field", expressionToken(expr))
		}
		project := fb.receiverPlace
		if fb.placeTrace != nil {
			project = fb.tracedReceiverPlace
		}
		place, mutable, err := project(plans, steps)
		if err != nil {
			return builtValue{}, sema.Type{}, err
		}
		if !mutable {
			return builtValue{}, sema.Type{}, fb.unsupported("element write through a shared receiver", expressionToken(expr))
		}
		return place, plans[len(plans)-1].MemberType, nil
	}
	switch step := fb.pathStep(expr).(type) {
	case *ast.PrefixExpression:
		if step.Operator == "*" {
			typ, _ := fb.owner.analyzer.ResolvedTypeOf(step)
			place, err := fb.referentPlace(step.Right)
			return place, typ, err
		}
	case *ast.Identifier:
		owned, stored := fb.ownedStorageOf(step)
		if !stored {
			typ, _ := fb.owner.analyzer.ResolvedTypeOf(step)
			place, err := fb.storedRootPlace(step)
			return place, typ, err
		}
		fact, _ := fb.owner.analyzer.ResolvedBindingOf(step)
		return fb.ownedStoragePlace(owned, step.Token), fact.Type, nil
	case *ast.MemberExpression:
		base, _, err := fb.pathBasePlace(step.Object, fallible)
		if err != nil {
			return builtValue{}, sema.Type{}, err
		}
		field, resolved := fb.owner.analyzer.ResolvedStructMemberOf(step)
		if !resolved || field.Kind != sema.MemberStoredField {
			return builtValue{}, sema.Type{}, fb.unsupported("element path through an unresolved field", step.Token)
		}
		fieldType, err := fb.owner.internType(field.MemberType)
		if err != nil {
			return builtValue{}, sema.Type{}, err
		}
		baseType, _ := fb.owner.module.Types.Lookup(base.typ)
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fieldType, Mutable: baseType.Mutable})
		return fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{base.id}, StructField: StructFieldID(field.FieldID), Location: location(step.Token)}, placeType), field.MemberType, nil
	case *ast.IndexExpression:
		array, _, err := fb.pathBasePlace(step.Left, fallible)
		if err != nil {
			return builtValue{}, sema.Type{}, err
		}
		plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(step)
		if !ok {
			return builtValue{}, sema.Type{}, fb.unsupported("element path without a resolved fixed-array index", step.Token)
		}
		if _, fixed := sema.FixedArrayLength(plan.ArrayType); !fixed {
			return builtValue{}, sema.Type{}, fb.unsupported("element path through a non-fixed-array index", step.Token)
		}
		place, err := fb.guardedArrayElement(step, array, plan, fallible)
		return place, plan.ElementType, err
	}
	return builtValue{}, sema.Type{}, fb.unsupported("element path step", expressionToken(expr))
}

// pathBasePlace is the Place a path step selects from: the referent when the
// base is a reference, else the Place of the base itself.
// Rules: rules/memory/reference_model.md — reference-mediated Place access; rules/collections/collections.md — § 8.3.
func (fb *functionBuilder) pathBasePlace(base ast.Expression, fallible *fallibleElementWrite) (builtValue, sema.Type, error) {
	if typ, typed := fb.owner.analyzer.ResolvedTypeOf(base); typed && typ.Kind == sema.ReferenceType && typ.Element != nil {
		place, err := fb.referentPlace(base)
		fb.tracePlace(base, tracedPlace{place: place})
		return place, *typ.Element, err
	}
	place, typ, err := fb.elementPathPlace(base, fallible)
	fb.tracePlace(base, tracedPlace{place: place})
	return place, typ, err
}

// guardedArrayElement evaluates the original index and forms the element
// Place of a fixed-array Place, guarded by its bounds check.
// Rules: rules/collections/collections.md — § 8.3; rules/compiler/semantic_ir.md — § 126.17.
func (fb *functionBuilder) guardedArrayElement(target *ast.IndexExpression, array builtValue, plan sema.ResolvedArrayIndexPlan, fallible *fallibleElementWrite) (builtValue, error) {
	elementType, err := fb.owner.internType(plan.ElementType)
	if err != nil {
		return builtValue{}, err
	}
	indexType, err := fb.owner.internType(plan.IndexType)
	if err != nil {
		return builtValue{}, err
	}
	index, err := fb.buildExpr(target.Index, indexType)
	if err != nil {
		return builtValue{}, err
	}
	if index.typ != indexType {
		return builtValue{}, fmt.Errorf("array element index operand type mismatch")
	}
	arrayType, _ := fb.owner.module.Types.Lookup(array.typ)
	op := Operation{Kind: OpPlaceArrayElement, Operands: []ValueID{array.id, index.id}, ArrayIndexSigned: plan.IndexSigned, Location: location(target.Token)}
	switch plan.CheckKind {
	case sema.ArrayIndexProvenSafe:
		proof, proofOK := semanticArrayIndexProof(plan.ProofKind)
		if !proofOK || plan.FailureMode != sema.ArrayIndexFailureNone {
			return builtValue{}, fmt.Errorf("invalid proven-safe array element plan")
		}
		op.ArrayCheckKind, op.ArrayProofKind = ArrayIndexProvenSafe, proof
		if plan.ConstantIndex != nil {
			op.Integer = new(big.Int).Set(plan.ConstantIndex)
		}
	case sema.ArrayIndexRuntimeCheck:
		if (fallible != nil) != (plan.FailureMode == sema.ArrayIndexFailureFallible) || fallible == nil && plan.FailureMode != sema.ArrayIndexFailureOrdinary {
			return builtValue{}, fb.unsupported("array element failure mode without its resolved try boundary", target.Token)
		}
		boolType, err := fb.boolType()
		if err != nil {
			return builtValue{}, err
		}
		predicate := fb.result(Operation{Kind: OpPlaceArrayIndexInBounds, Operands: []ValueID{array.id, index.id}, ArrayIndexSigned: plan.IndexSigned, Location: location(target.Token)}, boolType)
		success, failure := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{predicate.id}, Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, Location: location(target.Token)})
		fb.current = failure
		if fallible != nil {
			if err := fb.fallibleElementFailure(fallible); err != nil {
				return builtValue{}, err
			}
		} else {
			fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "fixed-array-index", Location: location(target.Token)})
		}
		fb.current = success
		op.ArrayCheckKind, op.ArrayProofKind, op.ArrayGuard = ArrayIndexRuntimeCheck, ArrayIndexProofGuarded, predicate.id
	default:
		return builtValue{}, fmt.Errorf("array element has check kind %q", plan.CheckKind)
	}
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: elementType, Mutable: arrayType.Mutable})
	place := fb.placeResult(op, placeType)
	fb.tracePlace(target, tracedPlace{place: place, index: index, indexed: true, signed: plan.IndexSigned})
	return place, nil
}

// replaceOwnedElementPlace evaluates the replacement of an owned sequence
// element after its guarded Place was formed and installs it through
// own.replace-place, destroying the old element exactly once; a moved source
// is consumed by own.move and cleanup.cancel while its value is built.
// Rules: rules/collections/collections.md — § 8.4; rules/memory/destruction.md — §§ 4, 13.
func (fb *functionBuilder) replaceOwnedElementPlace(stmt *ast.AssignmentStatement, place builtValue, elementType TypeID, element sema.Type) error {
	value, err := fb.buildExpr(stmt.Value, elementType)
	if err != nil {
		return err
	}
	planID, err := fb.owner.importDestructionPlans(sema.ResolveDestructionPlans(element), element)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpOwnReplacePlace, Operands: []ValueID{place.id, value.id}, Ownership: &OwnershipFacts{DestructionPlan: planID}, Location: location(stmt.Token)})
	return nil
}

// verifyGuardedReplacementSources rejects premature source consumption: a
// moved value that own.replace-place installs into a runtime-guarded element
// Place must be moved after that Place was formed on the in-bounds edge, in
// the same block, so a failed bounds check never consumes the source
// (MD124-48; collections.md § 8.4).
// Rules: rules/compiler/semantic_ir.md — § 126.17; rules/collections/collections.md — § 8.4.
func verifyGuardedReplacementSources(fn *Function) error {
	type site struct {
		block BlockID
		index int
		op    Operation
	}
	definitions := map[ValueID]site{}
	for _, block := range fn.Blocks {
		for index, op := range block.Operations {
			for _, result := range op.Results {
				definitions[result.ID] = site{block.ID, index, op}
			}
		}
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind != OpOwnReplacePlace || len(op.Operands) != 2 {
				continue
			}
			place, placed := definitions[op.Operands[0]]
			source, moved := definitions[op.Operands[1]]
			if !placed || !moved || source.op.Kind != OpOwnMove || place.op.ArrayCheckKind != ArrayIndexRuntimeCheck {
				continue
			}
			switch place.op.Kind {
			case OpPlaceArrayElement, OpSliceElementPlace, OpDynamicArrayElementPlace:
			default:
				continue
			}
			if source.block != place.block || source.index < place.index {
				return fmt.Errorf("^%d own.replace-place consumes its source before the guarded element Place is formed", block.ID)
			}
		}
	}
	return nil
}
