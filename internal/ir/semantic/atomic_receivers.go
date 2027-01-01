package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// OpAtomicNew is the constructor Atomic(value): one unpublished atomic object
// whose initial value is the operand. It is the only operation that yields an
// atomic<T> value; the object's storage takes that value over.
// Rules: rules/concurrency/atomics.md — §§ 11, 33(1); rules/compiler/semantic_ir.md — § 123A(5).
const OpAtomicNew OpKind = "atomic.new"

// buildAtomicConstructor builds Atomic(value) from the type Sema resolved.
// Rules: rules/concurrency/atomics.md — § 11; rules/compiler/semantic_ir.md — § 123A(5).
func (fb *functionBuilder) buildAtomicConstructor(call *ast.CallExpression) (builtValue, bool, error) {
	callee, ok := call.Callee.(*ast.Identifier)
	if !ok || callee.Value != "Atomic" || len(call.Arguments) != 1 {
		return builtValue{}, false, nil
	}
	if _, constructor := fb.owner.analyzer.AtomicTypeAt(callee.Token.File, callee.Token.Line, callee.Token.Column); !constructor {
		return builtValue{}, false, nil
	}
	typ, typed := fb.owner.analyzer.ResolvedTypeOf(call)
	element, atomic := sema.AtomicElementType(typ)
	if !typed || !atomic {
		return builtValue{}, false, nil
	}
	if fb.owner.maxPackage < referenceLoweringPackage {
		return builtValue{}, true, fb.unsupported("atomic objects need package-15 references", callee.Token)
	}
	object, err := fb.owner.internType(typ)
	if err != nil {
		return builtValue{}, true, err
	}
	elementID, err := fb.owner.internType(element)
	if err != nil {
		return builtValue{}, true, err
	}
	value, err := fb.buildExpr(call.Arguments[0], elementID)
	if err != nil {
		return builtValue{}, true, err
	}
	return fb.result(Operation{Kind: OpAtomicNew, Operands: []ValueID{value.id}, Location: location(callee.Token)}, object), true, nil
}

// verifyAtomicNew checks that the constructor yields the atomic object type of
// its operand.
// Rules: rules/compiler/semantic_ir.md — § 123A(5).
func verifyAtomicNew(module *Module, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) != 1 || len(op.Results) != 1 || len(op.Successors) != 0 {
		return fmt.Errorf("invalid atomic.new: one value and one object")
	}
	object, _ := module.Types.Lookup(op.Results[0].Type)
	if object.Kind != TypeAtomic || object.Element != values[op.Operands[0]].Type {
		return fmt.Errorf("invalid atomic.new: the object does not hold the type of its value")
	}
	return nil
}

// holdsAtomicObject reports a type with an atomic object in its own storage:
// Atomic[T], or a struct field or fixed-array element of one. A value of it
// needs one location, since the object is identified by its storage.
// Rules: rules/concurrency/atomics.md — §§ 7(4), 31(1), 34.
func holdsAtomicObject(module *Module, id TypeID) bool {
	return holdsAtomicObjectAt(module, id, 0)
}

// holdsAtomicObjectAt is holdsAtomicObject with a bounded recursion depth.
// Rules: rules/concurrency/atomics.md — §§ 7(4), 34.
func holdsAtomicObjectAt(module *Module, id TypeID, depth int) bool {
	typ, ok := module.Types.Lookup(id)
	if !ok || depth > 64 {
		return false
	}
	switch typ.Kind {
	case TypeAtomic:
		return true
	case TypeNamed:
		return holdsAtomicObjectAt(module, typ.Base, depth+1)
	case TypeArray:
		return holdsAtomicObjectAt(module, typ.Element, depth+1)
	case TypeStruct:
		definition, found := structDefinition(module, id)
		if !found {
			return false
		}
		for _, field := range definition.Fields {
			if holdsAtomicObjectAt(module, field.Type, depth+1) {
				return true
			}
		}
	}
	return false
}

// atomicReceiver is the object operand of an atomic operation. A proven
// reference held by a binding is the operand itself; every other receiver is
// the Place of the object, reached without reading it: a local, a static, a
// field or element below one, or the referent of a reference, whose validity
// is checked first.
// Rules: rules/concurrency/atomics.md — §§ 12(5), 31(3)-(4), 32;
// rules/compiler/semantic_ir.md — § 123A(2).
func (fb *functionBuilder) atomicReceiver(receiver ast.Expression, plan sema.ResolvedAtomicMemoryOperation, site lexer.Token) (builtValue, error) {
	typ, typed := fb.owner.analyzer.ResolvedTypeOf(receiver)
	if !typed {
		return builtValue{}, fb.unsupported("atomic object operation without a resolved receiver", site)
	}
	if typ.Kind == sema.ReferenceType {
		if holder, ok := receiver.(*ast.Identifier); ok {
			id, err := fb.owner.internType(typ)
			if err != nil {
				return builtValue{}, err
			}
			if fact, known := fb.owner.analyzer.ResolvedBindingOf(holder); known {
				if held := fb.references[fb.bindings[fact.ID].value]; held != nil && held.Validity == ReferenceValidity(sema.ReferenceValidityProven) {
					return fb.buildExpr(receiver, id)
				}
			}
		}
		return fb.referentPlace(receiver)
	}
	if fb.isReceiverSelf(receiver) {
		place, _, err := fb.receiverRootPlace(locationFromExpression(receiver))
		return place, err
	}
	if plans, steps, rooted, ok := fb.receiverFieldPath(receiver); rooted && ok {
		place, _, err := fb.receiverPlace(plans, steps)
		return place, err
	}
	resolved, ok := fb.owner.analyzer.ResolvedPlaceOf(receiver)
	if !ok && plan.StorageResolved {
		resolved, ok = plan.Storage.Place(), true
	}
	if !ok {
		return builtValue{}, fb.unsupported("atomic object operation on a receiver without a resolved Place", site)
	}
	if holder, steps := referencePath(receiver); holder != nil && len(steps) != 0 {
		if fact, known := fb.owner.analyzer.ResolvedBindingOf(holder); known && fact.Type.Kind == sema.ReferenceType {
			_, metadata, err := fb.referenceHolder(holder)
			if err != nil {
				return builtValue{}, err
			}
			place, _, _, err := fb.derefHolderPlace(receiver, sema.ReferenceValidityPolicy(metadata.Validity), resolved, "atomic object through a reference holder")
			return place, err
		}
	}
	provenance := sema.ReferenceProvenanceLocal
	if resolved.RootKind == sema.PlaceRootStatic {
		provenance = sema.ReferenceProvenanceStatic
	}
	borrow := sema.ResolvedReferencePlan{Place: resolved, Facts: sema.ReferenceFacts{Provenance: provenance, AddressSpace: sema.AddressSpaceOrdinary}}
	place, err := fb.lowerBorrowPlace(&ast.RefExpression{Token: site, Value: receiver}, borrow)
	if err != nil {
		return builtValue{}, err
	}
	// A value without storage would give each operation its own copy.
	for root := place.id; ; {
		definition, known := fb.definitionOf(root)
		if known && definition.Kind == OpPlaceValueRoot {
			return builtValue{}, fb.unsupported("atomic object operation on a value without storage", site)
		}
		if !known || len(definition.Operands) == 0 {
			return place, nil
		}
		root = definition.Operands[0]
	}
}
