package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/sema"
)

// lowerRawReference lowers `pointer.AsRef` and `pointer.AsRefMut`: the
// pointer is evaluated once and forms an ordinary direct reference carrying
// Sema's facts, whose validity the unsafe caller asserts. No null, alignment
// or liveness check is added.
// Rules: rules/memory/raw_pointers.md — §§ 18(2)-(5), 18A, 32(7).
func (fb *functionBuilder) lowerRawReference(member *ast.MemberExpression) (builtValue, error) {
	property := member.Property.Token
	resolved, ok := fb.owner.analyzer.ResolvedRawReferenceConversionOf(member)
	if !ok || !resolved.Facts.Checkable() {
		return builtValue{}, fb.unsupported("raw-to-safe reference conversion without resolved facts", property)
	}
	authorizedAt, ok := fb.rawAccessAuthorization(nil)
	if !ok {
		return builtValue{}, fb.unsupported("raw-to-safe reference conversion without retained unsafe authorization", property)
	}
	pointerType, err := fb.owner.internType(resolved.Pointer)
	if err != nil {
		return builtValue{}, err
	}
	pointer, err := fb.buildExpr(member.Object, pointerType)
	if err != nil {
		return builtValue{}, err
	}
	pointer = fb.pointerCarrier(pointer, property)
	referenceType, err := fb.owner.internType(resolved.Reference)
	if err != nil {
		return builtValue{}, err
	}
	ownership := OwnershipSharedReference
	if resolved.Facts.MutableAuthority {
		ownership = OwnershipMutableReference
	}
	loc := location(property)
	value := fb.newValue(referenceType, ownership, loc)
	metadata := referenceMetadataOf(resolved.Facts)
	fb.emit(Operation{Kind: OpReferenceFromRaw, Operands: []ValueID{pointer.id}, Results: []Value{value}, Reference: metadata, UnsafeAuthorization: &authorizedAt, Location: loc})
	fb.recordReference(value.ID, metadata)
	return builtValue{id: value.ID, typ: referenceType}, nil
}

// verifyRawReference checks a raw-to-safe conversion: it keeps the pointee
// type, starts a new borrow, retains its unsafe authorization and never claims
// a compiler proof of validity.
// Rules: rules/memory/raw_pointers.md — §§ 18(4)-(5), 18A(5), 32(7).
func verifyRawReference(module *Module, op Operation, values map[ValueID]Value) error {
	pointer, _ := module.Types.Lookup(firstOperandType(op, values))
	if len(op.Operands) != 1 || len(op.Results) != 1 || pointer.Kind != TypeRawPointer {
		return fmt.Errorf("invalid %s", op.Kind)
	}
	reference, ok := referenceType(module.Types, op.Results[0].Type)
	if !ok || reference.Element != pointer.Element {
		return fmt.Errorf("%s forms a direct reference to the pointee type", op.Kind)
	}
	if op.UnsafeAuthorization == nil {
		return fmt.Errorf("%s requires its unsafe authorization", op.Kind)
	}
	if err := verifyReferenceMetadata(op); err != nil {
		return err
	}
	if op.Reference.SourceBorrow != 0 {
		return fmt.Errorf("%s creates a new borrow and has no source borrow", op.Kind)
	}
	if op.Reference.Validity != ReferenceProven || op.Reference.ProofProvenance != sema.ReferenceProofUnsafeContract {
		return fmt.Errorf("%s validity rests on the unsafe caller's contract", op.Kind)
	}
	return nil
}

// OpRawPointerFromPlace is `.Ptr` through a safe reference: the address of the
// dereferenced Place as RawPtr[T], or of its first element for a fixed array.
const OpRawPointerFromPlace OpKind = "raw-pointer.from-place"

// referencePointer lowers `r.Ptr` of a holder of a safe reference: the
// reference is validated and dereferenced once, and the pointer keeps no
// borrow authority. result 0 asks for a pointer to the whole referent; handled
// is false for any other binding.
// Rules: rules/memory/raw_pointers.md — §§ 8(3), 17(3)-(9), 32.
func (fb *functionBuilder) referencePointer(holder *ast.Identifier, result TypeID) (builtValue, bool, error) {
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(holder)
	if !ok {
		return builtValue{}, false, nil
	}
	held := fb.bindings[fact.ID]
	if reference, isReference := referenceType(fb.owner.module.Types, held.typ); !isReference || !rawPointeeAdmitted(fb.owner.module, reference.Element) {
		return builtValue{}, false, nil
	}
	place, _, _, err := fb.derefWholeHolder(holder)
	if err != nil {
		return builtValue{}, true, err
	}
	if result == 0 {
		referent, _ := placeType(fb.owner.module.Types, place.typ)
		result = fb.owner.module.Types.Intern(Type{Kind: TypeRawPointer, Element: referent.Element})
	}
	return fb.result(Operation{Kind: OpRawPointerFromPlace, Operands: []ValueID{place.id}, Location: location(holder.Token)}, result), true, nil
}

// findAddressedBindings finds, before any code is built, the locals and
// parameters of body whose own address, or that of a stored field or element,
// `.Ptr` takes.
// Rules: rules/memory/raw_pointers.md — § 17(7)-(9).
func (fb *functionBuilder) findAddressedBindings(body *ast.BlockStatement) map[sema.BindingID]bool {
	addressed := map[sema.BindingID]bool{}
	_ = walk.Inspect(body, func(node any) error {
		member, ok := node.(*ast.MemberExpression)
		if !ok || member.Property == nil || member.Property.Value != "Ptr" {
			return nil
		}
		site := member.Property.Token
		if known, resolved := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column); !resolved || known.ID != "CKM-PTR-VALUE" {
			return nil
		}
		// `.Ptr` of a string is its stored data pointer, not the address of
		// the binding that holds the string.
		if fb.receiverIsStringValue(member.Object) {
			return nil
		}
		if root, ok := fb.elementPathRoot(member.Object).(*ast.Identifier); ok {
			if fact, known := fb.owner.analyzer.ResolvedBindingOf(root); known {
				addressed[fact.ID] = true
			}
		}
		return nil
	})
	return addressed
}

// verifyRawPointerFromPlace checks that the address names the referent of a
// Place and points at its type or, for a fixed array, its first element.
// Rules: rules/memory/raw_pointers.md — §§ 17(7), 32.
func verifyRawPointerFromPlace(module *Module, op Operation, values map[ValueID]Value) error {
	place, ok := placeType(module.Types, firstOperandType(op, values))
	if !ok || len(op.Operands) != 1 || len(op.Results) != 1 {
		return fmt.Errorf("%s requires one Place operand and one result", op.Kind)
	}
	pointer, _ := module.Types.Lookup(op.Results[0].Type)
	array, _ := module.Types.Lookup(place.Element)
	if pointer.Kind != TypeRawPointer || pointer.Element != place.Element && (array.Kind != TypeArray || pointer.Element != array.Element) {
		return fmt.Errorf("%s points at the Place element type or a fixed array's first element", op.Kind)
	}
	return nil
}

// isRawReference reports a reference formed from a raw pointer.
// Rules: rules/memory/raw_pointers.md — § 18A.
func (fb *functionBuilder) isRawReference(value ValueID) bool {
	metadata := fb.references[value]
	return metadata != nil && metadata.Provenance == string(sema.ReferenceProvenanceRawPointer)
}

// isDynamicReference reports a reference validated against its Arena's epoch,
// also one just unwrapped from the Result of its allocation.
// Rules: rules/memory/layout.md — § 22(6).
func (fb *functionBuilder) isDynamicReference(value ValueID) bool {
	metadata := fb.references[value]
	return metadata != nil && metadata.Validity == ReferenceDynamicEpoch || fb.okUnwrapped(value)
}

// holdsReference reports a holder that has been given a reference of a kind,
// such as one formed from a raw pointer.
// Rules: rules/memory/raw_pointers.md — § 18A; rules/memory/layout.md — § 22(6).
func (fb *functionBuilder) holdsReference(storage StorageID, kind func(ValueID) bool) bool {
	for _, block := range fb.fn.Blocks {
		for _, op := range block.Operations {
			if (op.Kind == OpStorageInit || op.Kind == OpStorageStore) && op.Storage == storage && len(op.Operands) == 1 && kind(op.Operands[0]) {
				return true
			}
		}
	}
	return false
}
