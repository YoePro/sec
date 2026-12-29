package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// The ordinary typed raw-pointer operations (raw_pointers.md §§ 9, 11-12,
// 14): Read and Write of a scalar pointee, element and byte arithmetic, the
// element difference and uint-to-RawPtr conversion. Each keeps its operation
// identity and unsafe provenance; none attaches non-null, bounds, alignment
// or lifetime facts (§ 32). Aggregate pointees stay an explicit boundary.
const (
	OpRawPointerRead       OpKind = "raw-pointer.read"
	OpRawPointerWrite      OpKind = "raw-pointer.write"
	OpRawPointerOffset     OpKind = "raw-pointer.offset"
	OpRawPointerAddBytes   OpKind = "raw-pointer.add-bytes"
	OpRawPointerDifference OpKind = "raw-pointer.difference"
	OpRawPointerFromUint   OpKind = "raw-pointer.from-uint"
	// OpRawPointerNull is the unsafe `null` sentinel at its RawPtr[T]
	// context type (raw_pointers.md § 7(9a)); `is null` and `is not null`
	// compare against it with raw-pointer.compare.
	OpRawPointerNull OpKind = "raw-pointer.null"
)

// rawScalarPointee reports a pointee the native track reads and writes as
// one value: bool, byte, char, rune, fixed or target-sized integers, floats,
// decimals, strings and raw pointers, and named types over one of them (a named
// type has no bits of its own; layout.md § 18).
// Rules: rules/memory/raw_pointers.md — §§ 11(5), 33(3).
func rawScalarPointee(types *TypeTable, id TypeID) bool {
	typ, ok := types.Lookup(id)
	for depth := 0; ok && typ.Kind == TypeNamed && len(typ.Contracts) == 0 && depth < 64; depth++ {
		typ, ok = types.Lookup(typ.Base)
	}
	if !ok {
		return false
	}
	switch typ.Kind {
	case TypeBool, TypeByte, TypeInt, TypeUint, TypeFloat, TypeRawPointer,
		TypeChar, TypeRune, TypeDecimal, TypeDecimal128, TypeString:
		// A string moves as its immutable descriptor (layout.md § 20(6));
		// Sema already rejects owning pointees (§ 12(4)).
		return true
	}
	return false
}

// rawPointeeAdmitted extends the scalar pointees to plain data: named types
// (constrained ones too), integer enums, and structs, fixed arrays, Result
// and unions whose every field, element or payload is admitted, so a raw
// Read/Write moves exactly the placed bytes and no ownership, destruction or
// descriptor is involved (raw_pointers.md §§ 11(5), 12, 33(3); layout.md
// §§ 11-13).
// Rules: rules/memory/raw_pointers.md — §§ 11-12, 33.
func rawPointeeAdmitted(module *Module, id TypeID) bool {
	return rawPointeeAdmittedAt(module, id, 0)
}

// rawPointeeAdmittedAt is rawPointeeAdmitted with a bounded recursion depth.
// Rules: rules/memory/raw_pointers.md — § 11(5).
func rawPointeeAdmittedAt(module *Module, id TypeID, depth int) bool {
	if module == nil || depth > 64 {
		return false
	}
	if rawScalarPointee(module.Types, id) {
		return true
	}
	typ, ok := module.Types.Lookup(id)
	if !ok {
		return false
	}
	switch typ.Kind {
	case TypeNamed:
		// A constrained named pointee is admitted: a valid T representation
		// is the programmer's Read/Write obligation (§§ 11(4), 12(2)).
		return rawPointeeAdmittedAt(module, typ.Base, depth+1)
	case TypeRegister:
		// Exact bytes in the declared byte order (layout.md § 17(6)-(8)).
		return true
	case TypeEnum:
		for _, definition := range module.Enums {
			if definition.TypeID == id {
				return definition.RepresentationKind == EnumRepresentationInteger || definition.RepresentationKind == EnumRepresentationBitBacked
			}
		}
	case TypeResult:
		return rawPointeeAdmittedAt(module, typ.Success, depth+1) && rawPointeeAdmittedAt(module, typ.Error, depth+1)
	case TypeUnion:
		for _, definition := range module.Unions {
			if definition.TypeID != id {
				continue
			}
			for _, variant := range definition.Variants {
				switch variant.Kind {
				case UnionVariantSingle:
					if !rawPointeeAdmittedAt(module, variant.Payload, depth+1) {
						return false
					}
				case UnionVariantFields:
					for _, field := range variant.PayloadFields {
						if !rawPointeeAdmittedAt(module, field.Type, depth+1) {
							return false
						}
					}
				}
			}
			return true
		}
	case TypeArray:
		return typ.Length != "" && rawPointeeAdmittedAt(module, typ.Element, depth+1)
	case TypeStruct:
		for _, definition := range module.Structs {
			if definition.TypeID != id {
				continue
			}
			for _, field := range definition.Fields {
				if !rawPointeeAdmittedAt(module, field.Type, depth+1) {
					return false
				}
			}
			return true
		}
	}
	return false
}

// rawAccessAuthorization is the unsafe context that admits a raw operation:
// the call's own unsafe prefix, the innermost unsafe block, or the unsafe
// function. Sema has already required one.
// Rules: rules/memory/unsafe.md — §§ 7, 47; rules/memory/raw_pointers.md — § 32(3).
func (fb *functionBuilder) rawAccessAuthorization(call *ast.CallExpression) (Location, bool) {
	switch {
	case call != nil && call.HasUnsafePrefix():
		return location(call.Unsafe), true
	case len(fb.unsafeScopes) > 0:
		return fb.unsafeScopes[len(fb.unsafeScopes)-1], true
	case fb.fn.Unsafe:
		return fb.fn.Location, true
	}
	return Location{}, false
}

// buildRawPointerCall lowers the compiler-known Read, Write, Offset,
// AddBytes and Difference members of a RawPtr receiver. The receiver is
// evaluated before the arguments, each once.
// Rules: rules/memory/raw_pointers.md — §§ 11, 12, 14, 32(4).
func (fb *functionBuilder) buildRawPointerCall(call *ast.CallExpression) (builtValue, bool, error) {
	member, ok := call.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return builtValue{}, false, nil
	}
	site := member.Property.Token
	known, ok := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column)
	if !ok {
		return builtValue{}, false, nil
	}
	kind := map[string]OpKind{
		"CKM-RAWPTR-READ":       OpRawPointerRead,
		"CKM-RAWPTR-WRITE":      OpRawPointerWrite,
		"CKM-RAWPTR-OFFSET":     OpRawPointerOffset,
		"CKM-RAWPTR-ADDBYTES":   OpRawPointerAddBytes,
		"CKM-RAWPTR-DIFFERENCE": OpRawPointerDifference,
	}[known.ID]
	if kind == "" {
		return builtValue{}, false, nil
	}
	source, ok := fb.owner.analyzer.ResolvedTypeOf(member.Object)
	if !ok || source.Kind != sema.RawPtrType {
		return builtValue{}, true, fb.unsupported("raw-pointer member on an unresolved receiver", site)
	}
	pointerType, err := fb.owner.internType(source)
	if err != nil {
		return builtValue{}, true, err
	}
	element, _ := rawPointerElement(fb.owner.module.Types, pointerType)
	if !rawPointeeAdmitted(fb.owner.module, element) {
		return builtValue{}, true, fb.unsupported("raw-pointer "+known.Name+" over a managed or constrained pointee", site)
	}
	authorizedAt, ok := fb.rawAccessAuthorization(call)
	if !ok {
		return builtValue{}, true, fb.unsupported("raw-pointer access without retained unsafe authorization", site)
	}
	pointer, err := fb.buildExpr(member.Object, pointerType)
	if err != nil {
		return builtValue{}, true, err
	}
	pointer = fb.pointerCarrier(pointer, site)
	operation := Operation{Kind: kind, Operands: []ValueID{pointer.id}, UnsafeAuthorization: &authorizedAt, Location: location(site)}
	intType, err := fb.owner.internType(sema.Type{Name: "int", Kind: sema.IntType})
	if err != nil {
		return builtValue{}, true, err
	}
	var argumentType TypeID
	switch kind {
	case OpRawPointerWrite:
		argumentType = element
	case OpRawPointerOffset, OpRawPointerAddBytes:
		argumentType = intType
	case OpRawPointerDifference:
		argumentType = pointerType
	}
	if argumentType != 0 {
		if len(call.Arguments) != 1 {
			return builtValue{}, true, fb.unsupported("raw-pointer "+known.Name+" arity", site)
		}
		argument, err := fb.buildExpr(call.Arguments[0], argumentType)
		if err != nil {
			return builtValue{}, true, err
		}
		operation.Operands = append(operation.Operands, fb.pointerArgument(kind, argument, site).id)
	}
	switch kind {
	case OpRawPointerWrite:
		fb.emit(operation)
		return builtValue{}, true, nil
	case OpRawPointerRead:
		return fb.result(operation, element), true, nil
	case OpRawPointerDifference:
		return fb.result(operation, intType), true, nil
	}
	// Arithmetic on a named pointer yields the type Sema gave the call.
	resultType := pointer.typ
	if typ, known := fb.owner.analyzer.ResolvedTypeOf(call); known && typ.Kind == sema.RawPtrType {
		if resultType, err = fb.owner.internType(typ); err != nil {
			return builtValue{}, true, err
		}
	}
	moved := fb.result(operation, pointer.typ)
	if resultType != pointer.typ {
		moved = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{moved.id}, Location: location(site)}, resultType)
	}
	return moved, true, nil
}

// pointerArgument reads the address of Difference's named operand; the
// argument of every other operation keeps its own type.
// Rules: rules/memory/raw_pointers.md — § 14.
func (fb *functionBuilder) pointerArgument(kind OpKind, argument builtValue, at lexer.Token) builtValue {
	if kind != OpRawPointerDifference {
		return argument
	}
	return fb.pointerCarrier(argument, at)
}

// verifyRawPointerAccess checks operand and result types of the typed raw
// operations and their unsafe provenance.
// Rules: rules/memory/raw_pointers.md — §§ 9, 11-12, 14, 32(6).
func verifyRawPointerAccess(module *Module, op Operation, values map[ValueID]Value) error {
	types := module.Types
	if op.UnsafeAuthorization == nil || len(op.Successors) != 0 {
		return fmt.Errorf("%s requires its unsafe authorization", op.Kind)
	}
	typeOf := func(index int) (Type, TypeID) {
		if index >= len(op.Operands) {
			return Type{}, 0
		}
		id := values[op.Operands[index]].Type
		typ, _ := types.Lookup(id)
		return typ, id
	}
	isTargetInt := func(id TypeID) bool {
		typ, _ := types.Lookup(id)
		return typ.Kind == TypeInt && typ.TargetSize
	}
	if op.Kind == OpRawPointerNull {
		result, _ := types.Lookup(op.Results[0].Type)
		if len(op.Operands) != 0 || len(op.Results) != 1 || result.Kind != TypeRawPointer {
			return fmt.Errorf("raw-pointer.null has no operands and yields a RawPtr")
		}
		return nil
	}
	pointer, pointerID := typeOf(0)
	if op.Kind == OpRawPointerFromUint {
		result, _ := types.Lookup(op.Results[0].Type)
		if len(op.Operands) != 1 || len(op.Results) != 1 || pointer.Kind != TypeUint || !pointer.TargetSize || result.Kind != TypeRawPointer {
			return fmt.Errorf("raw-pointer.from-uint converts a uint to a RawPtr")
		}
		return nil
	}
	if pointer.Kind != TypeRawPointer || !rawPointeeAdmitted(module, pointer.Element) {
		return fmt.Errorf("%s requires a RawPtr to a plain-data pointee", op.Kind)
	}
	want := map[OpKind][2]int{OpRawPointerRead: {1, 1}, OpRawPointerWrite: {2, 0}, OpRawPointerOffset: {2, 1}, OpRawPointerAddBytes: {2, 1}, OpRawPointerDifference: {2, 1}}[op.Kind]
	if len(op.Operands) != want[0] || len(op.Results) != want[1] {
		return fmt.Errorf("%s has the wrong number of operands or results", op.Kind)
	}
	switch op.Kind {
	case OpRawPointerRead:
		if op.Results[0].Type != pointer.Element {
			return fmt.Errorf("raw-pointer.read must yield the pointee type")
		}
	case OpRawPointerWrite:
		if _, value := typeOf(1); value != pointer.Element {
			return fmt.Errorf("raw-pointer.write must store the pointee type")
		}
	case OpRawPointerOffset, OpRawPointerAddBytes:
		element, _ := types.Lookup(pointer.Element)
		if _, count := typeOf(1); !isTargetInt(count) || op.Results[0].Type != pointerID || (op.Kind == OpRawPointerAddBytes && element.Kind != TypeByte) {
			return fmt.Errorf("%s moves a RawPtr by an int and keeps its type", op.Kind)
		}
	case OpRawPointerDifference:
		if _, other := typeOf(1); other != pointerID || !isTargetInt(op.Results[0].Type) {
			return fmt.Errorf("raw-pointer.difference compares two pointers of one type and returns int")
		}
	}
	return nil
}

// OpStorageAddress is `.Ptr` of a plain-data local binding: the address of
// its storage slot as RawPtr[T], or of its first element for a fixed array. It allocates nothing, extends no lifetime and
// carries no borrow authority (raw_pointers.md § 17(7)-(9)).
const OpStorageAddress OpKind = "storage.address"

// buildLocalPlacePointer lowers `name.Ptr` of an ordinary local whose value
// is one scalar machine value; other receivers stay with their own paths.
// Rules: rules/memory/raw_pointers.md — §§ 8(3), 17(7)-(9), 32.
func (fb *functionBuilder) buildLocalPlacePointer(receiver ast.Expression, typeID TypeID) (builtValue, bool, error) {
	identifier, ok := receiver.(*ast.Identifier)
	if !ok || !isRawPointerType(fb.owner.module.Types, typeID) {
		return builtValue{}, false, nil
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(identifier)
	if !ok {
		return builtValue{}, false, nil
	}
	if value, handled, err := fb.referencePointer(identifier, typeID); handled {
		return value, true, err
	}
	bind, ok := fb.bindings[fact.ID]
	if !ok || bind.storage == 0 || bind.capture != 0 || bind.referent != 0 {
		return builtValue{}, false, nil
	}
	if _, owned := fb.ownedStorages[fact.ID]; owned {
		return builtValue{}, false, nil
	}
	if !rawPointeeAdmitted(fb.owner.module, bind.typ) {
		return builtValue{}, false, nil
	}
	return fb.result(Operation{Kind: OpStorageAddress, Storage: bind.storage, Location: location(identifier.Token)}, typeID), true, nil
}

// firstElementPointer turns the address of a fixed array that is a field or
// element into the address of its first element, which `.Ptr` of an array
// yields. A C flexible-array member has the stored form of an array.
// Rules: rules/memory/raw_pointers.md — § 17(7)-(9); rules/platform/ffi.md — § 22;
// rules/compiler/compiler_known_members.md — "Ptr".
func (fb *functionBuilder) firstElementPointer(array builtValue, typeID TypeID, member *ast.MemberExpression) (builtValue, error) {
	types := fb.owner.module.Types
	pointer, _ := types.Lookup(array.typ)
	result, _ := types.Lookup(typeID)
	pointee, _ := types.Lookup(pointer.Element)
	if pointee.Kind != TypeArray || pointee.Element != result.Element {
		return builtValue{}, fb.unsupported("raw address of a field or element with a representation of its own", member.Token)
	}
	indexType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, err
	}
	at := location(member.Property.Token)
	first := fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int), Location: at}, indexType)
	return fb.result(Operation{Kind: OpRawPointerElement, Operands: []ValueID{array.id, first.id}, Location: at}, typeID), nil
}

// verifyStorageAddress checks that the address names a declared storage and
// points at exactly its element type.
// Rules: rules/memory/raw_pointers.md — §§ 17(7), 32.
func verifyStorageAddress(types *TypeTable, op Operation, resultType TypeID, storages map[StorageID]Storage) error {
	storage := storages[op.Storage]
	result, _ := types.Lookup(resultType)
	// `.Ptr` of a fixed array addresses its first element (CKM-PTR-VALUE);
	// a field or element chain starts from the whole array.
	firstElement := false
	if array, ok := types.Lookup(storage.Type); ok && array.Kind == TypeArray && array.Length != "" {
		firstElement = result.Element == array.Element
	}
	if len(op.Results) != 1 || storage.ID == 0 || result.Kind != TypeRawPointer || (result.Element != storage.Type && !firstElement) {
		return fmt.Errorf("storage.address requires a declared storage and RawPtr of its element type")
	}
	return nil
}

// buildRawPointerNull lowers the `null` sentinel at its RawPtr[T] type and
// `subject is [not] null` as one pointer comparison against it; the subject
// is evaluated once and never dereferenced (raw_pointers.md § 7(3), (9a)).
// Rules: rules/memory/raw_pointers.md — §§ 7, 16, 32; rules/platform/ffi.md — § 11.
func (fb *functionBuilder) buildRawPointerNull(expr ast.Expression, expected TypeID) (builtValue, bool, error) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		if expr.Value != "null" || len(expr.ForeignSeparators) != 0 {
			return builtValue{}, false, nil
		}
		typeID := expected
		if typ, ok := fb.owner.analyzer.TypeOf(expr); ok && (typ.Kind == sema.RawPtrType || typ.Kind == sema.ForeignFunctionType) {
			id, err := fb.owner.internType(typ)
			if err != nil {
				return builtValue{}, true, err
			}
			typeID = id
		}
		if !isRawPointerType(fb.owner.module.Types, typeID) {
			return builtValue{}, true, fb.unsupported("null without its RawPtr[T] context", expr.Token)
		}
		value, err := fb.nullPointer(typeID, expr.Token)
		return value, true, err
	case *ast.NullTestExpression:
		subjectType, ok := fb.owner.analyzer.TypeOf(expr.Subject)
		if !ok || subjectType.Kind != sema.RawPtrType && subjectType.Kind != sema.ForeignFunctionType {
			return builtValue{}, true, fb.unsupported("null test without a RawPtr subject", expr.Token)
		}
		typeID, err := fb.owner.internType(subjectType)
		if err != nil {
			return builtValue{}, true, err
		}
		subject, err := fb.buildExpr(expr.Subject, typeID)
		if err != nil {
			return builtValue{}, true, err
		}
		subject = fb.pointerCarrier(subject, expr.NullToken)
		null, err := fb.nullPointer(subject.typ, expr.NullToken)
		if err != nil {
			return builtValue{}, true, err
		}
		boolType, err := fb.boolType()
		if err != nil {
			return builtValue{}, true, err
		}
		predicate := IntegerCompareEQ
		if expr.Negated {
			predicate = IntegerCompareNE
		}
		return fb.result(Operation{Kind: OpRawPointerCompare, Operands: []ValueID{subject.id, null.id}, IntegerCompare: predicate, Location: location(expr.NullToken)}, boolType), true, nil
	}
	return builtValue{}, false, nil
}

// pointerCarrier reads the address of a named raw or C function pointer; any
// other value is returned unchanged.
// Rules: rules/memory/raw_pointers.md — § 3; rules/types/types.md — § 22.1.
func (fb *functionBuilder) pointerCarrier(value builtValue, at lexer.Token) builtValue {
	types := fb.owner.module.Types
	carrier := integerCarrierOf(types, value.typ)
	if carrier == value.typ || !typeHasKind(types, carrier, TypeRawPointer) {
		return value
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(at)}, carrier)
}

// nullPointer is the null sentinel under the innermost unsafe authorization.
// Rules: rules/memory/raw_pointers.md — § 7(9a); rules/memory/unsafe.md — § 7.
func (fb *functionBuilder) nullPointer(typeID TypeID, at lexer.Token) (builtValue, error) {
	authorizedAt, ok := fb.rawAccessAuthorization(nil)
	if !ok {
		return builtValue{}, fb.unsupported("null outside an unsafe context", at)
	}
	carrier := integerCarrierOf(fb.owner.module.Types, typeID)
	null := fb.result(Operation{Kind: OpRawPointerNull, UnsafeAuthorization: &authorizedAt, Location: location(at)}, carrier)
	if carrier != typeID {
		null = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{null.id}, Location: location(at)}, typeID)
	}
	return null, nil
}

// `.Ptr` of a field or element Place rooted in a plain-data local: the
// root's storage address projected by one raw step per field or element
// (raw_pointers.md § 17(7)-(9); layout.md §§ 11-13). Each step only computes
// an address inside the root's own storage; an element step keeps the
// source index's bounds check.
const (
	OpRawPointerField   OpKind = "raw-pointer.field"
	OpRawPointerElement OpKind = "raw-pointer.element"
)

// sequenceElementPointer is the address of an element of a dynamic array or a
// slice, taken from the element's bounds-checked Place.
// Rules: rules/memory/raw_pointers.md — § 17(7)-(9);
// rules/collections/collections.md — § 3.3.
func (fb *functionBuilder) sequenceElementPointer(index *ast.IndexExpression) (builtValue, bool, error) {
	var place builtValue
	var err error
	if plan, ok := fb.owner.analyzer.ResolvedDynamicArrayIndexPlanOf(index); ok && fb.owner.lowersDynamicArrays() {
		place, err = fb.lowerDynamicArrayElementPlace(index, plan)
	} else if plan, ok := fb.owner.analyzer.ResolvedSliceIndexPlanOf(index); ok && fb.owner.maxPackage >= sliceLoweringPackage {
		place, err = fb.lowerSliceElementPlace(index, plan)
	} else {
		return builtValue{}, false, nil
	}
	if err != nil {
		return builtValue{}, true, err
	}
	element, _ := placeType(fb.owner.module.Types, place.typ)
	if !rawPointeeAdmitted(fb.owner.module, element.Element) {
		return builtValue{}, true, fb.unsupported("raw address of a sequence element that owns a resource", index.Token)
	}
	pointer := fb.owner.module.Types.Intern(Type{Kind: TypeRawPointer, Element: element.Element})
	return fb.result(Operation{Kind: OpRawPointerFromPlace, Operands: []ValueID{place.id}, Location: location(index.Token)}, pointer), true, nil
}

// buildPlacePointer lowers the address of a Place chain of stored fields and
// fixed-array elements over a plain-data local binding. handled is false for
// receivers outside that shape, which keep their own paths.
// Rules: rules/memory/raw_pointers.md — §§ 17(7)-(9), 32;
// rules/types/arrays.md — bounds of a fixed-array index.
func (fb *functionBuilder) buildPlacePointer(place ast.Expression) (builtValue, bool, error) {
	pointerTo := func(element TypeID) TypeID {
		return fb.owner.module.Types.Intern(Type{Kind: TypeRawPointer, Element: element})
	}
	switch place := place.(type) {
	case *ast.PrefixExpression:
		// `(*r).Ptr` and `r.Ptr` name the same referent.
		if holder, ok := place.Right.(*ast.Identifier); ok && place.Operator == "*" {
			return fb.referencePointer(holder, 0)
		}
	case *ast.Identifier:
		if value, handled, err := fb.referencePointer(place, 0); handled {
			return value, true, err
		}
		fact, ok := fb.owner.analyzer.ResolvedBindingOf(place)
		if !ok {
			return builtValue{}, false, nil
		}
		bind, ok := fb.bindings[fact.ID]
		if !ok || bind.storage == 0 || bind.capture != 0 || bind.referent != 0 || !rawPointeeAdmitted(fb.owner.module, bind.typ) {
			return builtValue{}, false, nil
		}
		if _, owned := fb.ownedStorages[fact.ID]; owned {
			return builtValue{}, false, nil
		}
		return fb.result(Operation{Kind: OpStorageAddress, Storage: bind.storage, Location: location(place.Token)}, pointerTo(bind.typ)), true, nil
	case *ast.MemberExpression:
		plan, ok := fb.owner.analyzer.ResolvedStructMemberOf(place)
		if !ok || plan.Kind != sema.MemberStoredField {
			return builtValue{}, false, nil
		}
		base, handled, err := fb.buildPlacePointer(place.Object)
		if !handled || err != nil {
			return base, handled, err
		}
		fieldType, err := fb.owner.internType(plan.MemberType)
		if err != nil {
			return builtValue{}, true, err
		}
		return fb.result(Operation{Kind: OpRawPointerField, Operands: []ValueID{base.id}, StructField: StructFieldID(plan.FieldID), Location: location(place.Token)}, pointerTo(fieldType)), true, nil
	case *ast.IndexExpression:
		if value, handled, err := fb.sequenceElementPointer(place); handled {
			return value, true, err
		}
		plan, ok := fb.owner.analyzer.ResolvedArrayIndexPlanOf(place)
		if !ok || plan.IndexType.Kind != sema.IntType && plan.IndexType.Kind != sema.UintType {
			return builtValue{}, false, nil
		}
		base, handled, err := fb.buildPlacePointer(place.Left)
		if !handled || err != nil {
			return base, handled, err
		}
		arrayType, err := fb.owner.internType(plan.ArrayType)
		if err != nil {
			return builtValue{}, true, err
		}
		indexType, err := fb.owner.internType(plan.IndexType)
		if err != nil {
			return builtValue{}, true, err
		}
		elementType, err := fb.owner.internType(plan.ElementType)
		if err != nil {
			return builtValue{}, true, err
		}
		if index, ok := fb.owner.module.Types.Lookup(indexType); !ok || !index.TargetSize {
			return builtValue{}, true, fb.unsupported("raw element address with a fixed-width index", place.Token)
		}
		index, err := fb.buildExpr(place.Index, indexType)
		if err != nil {
			return builtValue{}, true, err
		}
		if plan.CheckKind != sema.ArrayIndexProvenSafe {
			// The bounds check reads the array value only for its static
			// length; the address itself never leaves the root's storage.
			array, err := fb.buildExpr(place.Left, arrayType)
			if err != nil {
				return builtValue{}, true, err
			}
			boolType, err := fb.boolType()
			if err != nil {
				return builtValue{}, true, err
			}
			predicate := fb.result(Operation{Kind: OpArrayIndexInBounds, Operands: []ValueID{array.id, index.id}, ArrayIndexSigned: plan.IndexSigned, Location: location(place.Token)}, boolType)
			success, failure := fb.newBlock(), fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{predicate.id}, Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, Location: location(place.Token)})
			fb.current = failure
			fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "fixed-array-index", Location: location(place.Token)})
			fb.current = success
		}
		return fb.result(Operation{Kind: OpRawPointerElement, Operands: []ValueID{base.id, index.id}, Location: location(place.Token)}, pointerTo(elementType)), true, nil
	}
	return builtValue{}, false, nil
}

// verifyRawPointerProjection checks that a field step names a stored field
// of the struct pointee and an element step a target-sized index into a
// fixed-array pointee, each returning RawPtr of the projected type.
// Rules: rules/memory/raw_pointers.md — §§ 17(7), 32.
func verifyRawPointerProjection(module *Module, op Operation, values map[ValueID]Value) error {
	types := module.Types
	if len(op.Operands) == 0 || len(op.Results) != 1 {
		return fmt.Errorf("%s requires a pointer operand and one result", op.Kind)
	}
	pointer, _ := types.Lookup(values[op.Operands[0]].Type)
	result, _ := types.Lookup(op.Results[0].Type)
	source, _ := types.Lookup(pointer.Element)
	if pointer.Kind != TypeRawPointer || result.Kind != TypeRawPointer {
		return fmt.Errorf("%s projects one RawPtr to another", op.Kind)
	}
	switch op.Kind {
	case OpRawPointerField:
		if len(op.Operands) != 1 || source.Kind != TypeStruct {
			return fmt.Errorf("raw-pointer.field requires a RawPtr to a struct")
		}
		for _, definition := range module.Structs {
			if definition.TypeID != pointer.Element {
				continue
			}
			for _, field := range definition.Fields {
				if field.ID == op.StructField && field.Type == result.Element {
					return nil
				}
			}
		}
		return fmt.Errorf("raw-pointer.field names no stored field of that type")
	case OpRawPointerElement:
		index, _ := types.Lookup(values[op.Operands[len(op.Operands)-1]].Type)
		if len(op.Operands) != 2 || source.Kind != TypeArray || source.Element != result.Element || !index.TargetSize || (index.Kind != TypeInt && index.Kind != TypeUint) {
			return fmt.Errorf("raw-pointer.element requires a RawPtr to a fixed array and a target-sized index")
		}
	}
	return nil
}
