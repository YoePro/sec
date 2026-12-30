package semantic

import (
	"fmt"
	"math/big"
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// A homogeneous native pack `values: ...T` is transported as a shared bounded
// view of argument storage in the caller's frame: the callee observes Len,
// elements and iteration through it, never owns or changes it, and cannot keep
// it. The caller evaluates every argument in order, stores the elements in one
// fixed array for the call, and ends that array right after the call, so owned
// elements are destroyed when the invocation ends. No heap is used.
//
// Rules:
//   - rules/declarations/functions.md — §§ 28-35
//   - rules/compiler/semantic_ir.md — § 27

// packIdentity is the first borrow and Place identity of pack transport; the
// range lies above every source identity Sema assigns and below the test state.
const packIdentity = 1 << 29

// homogeneousPack reports a `...T` parameter with one element type.
// Rules: rules/declarations/functions.md — §§ 28, 38A.
func (b *builder) homogeneousPack(parameter sema.FunctionParameter) bool {
	return parameter.Variadic && b.maxPackage >= sliceLoweringPackage
}

// packViewType is the source type whose layout a pack view has.
// Rules: rules/declarations/functions.md — § 29.
func packViewType(element sema.Type) sema.Type {
	return sema.Type{Name: "ref " + sema.TypeDisplayName(element) + "[]", Kind: sema.SliceType, Element: &element}
}

// packReference is the reference record of a pack view.
// Rules: rules/declarations/functions.md — §§ 29, 32.
func packReference(identity uint32, provenance sema.ReferenceProvenanceKind, proof string) *ReferenceMetadata {
	return &ReferenceMetadata{Borrow: identity, Lifetime: identity, Validity: ReferenceProven, ProofProvenance: proof,
		AddressSpace: AddressSpaceOrdinary, AddressStability: string(sema.AddressStabilityStable), Provenance: string(provenance)}
}

// packParameterReference is the record of the view a callee receives.
// Rules: rules/declarations/functions.md — § 32.
func packParameterReference() *ReferenceMetadata {
	return packReference(packIdentity, sema.ReferenceProvenanceParameter, "caller-owned-borrow")
}

// packElementSource names the pack an expression denotes.
// Rules: rules/declarations/functions.md — § 30.
func (fb *functionBuilder) packElementSource(expr ast.Expression) (sequenceSource, bool, error) {
	holder, ok := expr.(*ast.Identifier)
	if !ok || fb.owner.maxPackage < sliceLoweringPackage {
		return sequenceSource{}, false, nil
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(holder)
	if !ok || fact.Type.Kind != sema.VariadicPackType {
		return sequenceSource{}, false, nil
	}
	held, ok := fb.bindings[fact.ID]
	if !ok || fb.references[held.value] == nil {
		return sequenceSource{}, false, nil
	}
	typ, _ := fb.owner.module.Types.Lookup(held.typ)
	if typ.Kind != TypeSharedSlice {
		return sequenceSource{}, false, nil
	}
	return sequenceSource{value: builtValue{id: held.value, typ: held.typ}, element: typ.Element, facts: fb.references[held.value]}, true, nil
}

// buildHomogeneousPackFor lowers iteration over a homogeneous pack.
// Rules: rules/declarations/functions.md — § 30;
// rules/control-flow/flowcontrol_for.md — §§ 4-5, 16-17.
func (fb *functionBuilder) buildHomogeneousPackFor(stmt *ast.ForStatement) (bool, error) {
	source, pack, err := fb.packElementSource(stmt.Iterable)
	if !pack || err != nil {
		return pack, err
	}
	if stmt.Step != nil || len(stmt.Bindings) == 0 || len(stmt.Bindings) > 2 {
		return true, fb.unsupported("pack iteration binding form", stmt.Token)
	}
	for _, binding := range stmt.Bindings {
		if binding.Mode != ast.ForBindingValue {
			return true, fb.unsupported("pack iteration with a reference binding", binding.Token)
		}
	}
	if !package14TrivialValue(fb.owner.module, source.element) {
		return true, fb.unsupported("pack iteration by value over non-trivial elements", stmt.Token)
	}
	return true, fb.buildSequenceLoop(stmt, source, location(stmt.Token))
}

// buildPackExpression lowers the observations of a homogeneous pack: its Len
// and an element, or a stored field of one, read by a trivial copy.
// Rules: rules/declarations/functions.md — §§ 30, 33-34.
func (fb *functionBuilder) buildPackExpression(expr ast.Expression, expected TypeID) (builtValue, bool, error) {
	if fb.owner.maxPackage < sliceLoweringPackage || fb.typeHasKind(expected, TypeReference) {
		return builtValue{}, false, nil
	}
	loc := locationFromExpression(expr)
	switch expr := expr.(type) {
	case *ast.CallExpression:
		if name, ok := expr.Callee.(*ast.Identifier); !ok || name.Value != "len" || len(expr.Arguments) != 1 {
			return builtValue{}, false, nil
		}
		if source, pack, err := fb.packElementSource(expr.Arguments[0]); pack || err != nil {
			value, err := fb.packLength(source, loc)
			return value, true, err
		}
	case *ast.MemberExpression:
		if source, pack, err := fb.packElementSource(expr.Object); pack || err != nil {
			value, err := fb.packLength(source, loc)
			return value, true, err
		}
		return fb.readPackElement(expr, loc)
	case *ast.IndexExpression:
		return fb.readPackElement(expr, loc)
	}
	return builtValue{}, false, nil
}

// packLength is the number of arguments the invocation received.
// Rules: rules/declarations/functions.md — § 30.
func (fb *functionBuilder) packLength(source sequenceSource, loc Location) (builtValue, error) {
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpSliceLength, Operands: []ValueID{source.value.id}, Location: loc}, uintType), nil
}

// packElementPath reports a path of stored fields below one pack element.
// Rules: rules/declarations/functions.md — § 30.
func (fb *functionBuilder) packElementPath(expr ast.Expression) (*ast.IndexExpression, []*ast.MemberExpression, bool) {
	var fields []*ast.MemberExpression
	for {
		switch step := expr.(type) {
		case *ast.MemberExpression:
			plan, ok := fb.owner.analyzer.ResolvedStructMemberOf(step)
			if !ok || plan.Kind != sema.MemberStoredField {
				return nil, nil, false
			}
			fields = append([]*ast.MemberExpression{step}, fields...)
			expr = step.Object
		case *ast.IndexExpression:
			_, pack, _ := fb.packElementSource(step.Left)
			return step, fields, pack
		default:
			return nil, nil, false
		}
	}
}

// packElementPlace forms the read-only Place of an element, or of a stored
// field below it, behind the ordinary bounds check.
// Rules: rules/declarations/functions.md — §§ 30-31.
func (fb *functionBuilder) packElementPlace(index *ast.IndexExpression, fields []*ast.MemberExpression) (builtValue, error) {
	source, _, err := fb.packElementSource(index.Left)
	if err != nil {
		return builtValue{}, err
	}
	indexSema, ok := fb.owner.analyzer.ResolvedTypeOf(index.Index)
	if !ok {
		return builtValue{}, fb.unsupported("pack index without a resolved type", index.Token)
	}
	indexType, err := fb.owner.internType(fb.owner.concreteType(indexSema))
	if err != nil {
		return builtValue{}, err
	}
	position, err := fb.buildExpr(index.Index, indexType)
	if err != nil {
		return builtValue{}, err
	}
	signed, integer := semanticIntegerSigned(fb.owner.module.Types, position.typ)
	if !integer {
		return builtValue{}, fb.unsupported("pack index type", index.Token)
	}
	loc := location(index.Token)
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	if _, protected := fb.failurePoint(index); protected {
		return builtValue{}, fb.unsupported("try of a pack index", index.Token)
	}
	source.signedIndex = signed
	place := fb.sequenceElementPlace(source, position, boolType, false, loc)
	for _, field := range fields {
		plan, _ := fb.owner.analyzer.ResolvedStructMemberOf(field)
		fieldType, err := fb.owner.internType(fb.owner.concreteType(plan.MemberType))
		if err != nil {
			return builtValue{}, err
		}
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fieldType})
		place = fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{place.id}, StructField: StructFieldID(plan.FieldID), Location: location(field.Token)}, placeType)
	}
	return place, nil
}

// packElementReference gives the borrow of an element the storage and validity
// facts of the received view, under the borrow's own identity.
// Rules: rules/declarations/functions.md — § 32;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 60-63.
func (fb *functionBuilder) packElementReference(index *ast.IndexExpression, borrow *ReferenceMetadata) *ReferenceMetadata {
	source, _, _ := fb.packElementSource(index.Left)
	metadata := cloneReferenceMetadata(source.facts)
	metadata.Borrow, metadata.Lifetime, metadata.SourceBorrow = borrow.Borrow, borrow.Lifetime, 0
	return metadata
}

// readPackElement copies one trivially copyable element or field out.
// Rules: rules/declarations/functions.md — §§ 30, 34.
func (fb *functionBuilder) readPackElement(expr ast.Expression, loc Location) (builtValue, bool, error) {
	index, fields, pack := fb.packElementPath(expr)
	if !pack {
		return builtValue{}, false, nil
	}
	place, err := fb.packElementPlace(index, fields)
	if err != nil {
		return builtValue{}, true, err
	}
	typ, _ := fb.owner.module.Types.Lookup(place.typ)
	if !package14TrivialValue(fb.owner.module, typ.Element) {
		return builtValue{}, true, fb.unsupported("pack element read by value of a non-trivial type", expressionToken(expr))
	}
	return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, typ.Element), true, nil
}

// packArguments is the argument storage of one call being prepared.
type packArguments struct {
	element sema.Type
	typ     TypeID
	values  []ValueID
	view    *builtValue
	stored  *ownedStorage
	// cancels is the depth of the caller's pending argument transfers.
	cancels int
}

// buildPackCallArguments evaluates the arguments of a call whose last
// parameter is a homogeneous pack, in source order, and passes the values after
// the fixed parameters as one pack. A runtime-length source that is the whole
// pack is lent as it is.
// Rules: rules/declarations/functions.md — §§ 28, 33, 35, 38A(7);
// rules/declarations/spread.md — §§ 3-4.
func (fb *functionBuilder) buildPackCallArguments(call *ast.CallExpression, plan *sema.ResolvedCallArgumentPlan, parameters []sema.FunctionParameter) ([]ValueID, []ArgumentAction, *packArguments, error) {
	fixed := len(parameters) - 1
	element := parameters[fixed]
	element.Variadic = false
	element.Type = fb.owner.concreteType(element.Type)
	pack := &packArguments{element: element.Type, cancels: len(fb.pendingArgumentCancels)}
	var err error
	if pack.typ, err = fb.owner.internType(element.Type); err != nil {
		return nil, nil, nil, locateUnsupportedType(err, call.Token)
	}
	sources := make([]sema.ResolvedCallArgumentSource, 0, len(call.Arguments))
	if plan != nil {
		sources = plan.Sources
	} else {
		for _, argument := range call.Arguments {
			if _, spread := explicitMoveFree(argument).(*ast.SpreadExpression); spread {
				return nil, nil, nil, fb.unsupported("spread call argument without a resolved preparation plan", expressionToken(argument))
			}
			sources = append(sources, sema.ResolvedCallArgumentSource{Expression: argument})
		}
	}
	values, actions := []ValueID{}, []ArgumentAction{}
	take := func(value builtValue, action ArgumentAction) {
		if len(values) < fixed {
			values, actions = append(values, value.id), append(actions, action)
			return
		}
		pack.values = append(pack.values, value.id)
	}
	for _, source := range sources {
		token := expressionToken(source.Expression)
		if pack.view != nil {
			return nil, nil, nil, fb.unsupported("runtime-length spread beside other arguments of the same pack", token)
		}
		if !source.Spread {
			parameter := &element
			if len(values) < fixed {
				parameter = &parameters[len(values)]
			}
			value, action, err := fb.buildOrdinaryCallArgument(source.Expression, parameter)
			if err != nil {
				return nil, nil, nil, err
			}
			take(value, action)
			continue
		}
		container := fb.owner.concreteType(source.Type)
		if container.Kind == sema.ReferenceType && container.Element != nil {
			container = *container.Element
		}
		if _, known := sema.FixedArrayLength(container); known {
			if err := fb.spreadFixedArray(source.Expression, parameters, len(values), pack.typ, take); err != nil {
				return nil, nil, nil, err
			}
			continue
		}
		if len(values) < fixed || len(pack.values) != 0 {
			return nil, nil, nil, fb.unsupported("runtime-length spread beside other arguments of the same pack", token)
		}
		if source.Consuming && !fb.owner.concreteTriviallyDestructible(element.Type) {
			return nil, nil, nil, fb.unsupported("consuming spread of a pack with owned elements", token)
		}
		view, err := fb.lendRuntimePack(source.Expression, container, pack.typ)
		if err != nil {
			return nil, nil, nil, err
		}
		pack.view = &view
	}
	if len(values) != fixed {
		return nil, nil, nil, fmt.Errorf("pack call leaves a fixed parameter without a value")
	}
	if pack.view == nil {
		view, err := fb.storePack(pack, call.Token)
		if err != nil {
			return nil, nil, nil, err
		}
		pack.view = &view
	}
	return append(values, pack.view.id), append(actions, ArgumentSharedReference), pack, nil
}

// spreadFixedArray evaluates a fixed-array source once and copies its elements
// in index order.
// Rules: rules/declarations/spread.md — §§ 3-4.
func (fb *functionBuilder) spreadFixedArray(source ast.Expression, parameters []sema.FunctionParameter, supplied int, element TypeID, take func(builtValue, ArgumentAction)) error {
	if reference, ok := source.(*ast.RefExpression); ok {
		source = reference.Value
	}
	array, err := fb.buildExpr(source, 0)
	if err != nil {
		return err
	}
	token := expressionToken(source)
	typ, known := fb.owner.module.Types.Lookup(array.typ)
	length, exact := new(big.Int).SetString(typ.Length, 10)
	if !known || typ.Kind != TypeArray || !exact || !length.IsInt64() {
		return fb.unsupported("spread call source without a fixed-array value", token)
	}
	if !package14TrivialValue(fb.owner.module, typ.Element) {
		return fb.unsupported("spread of non-trivial elements into a pack", token)
	}
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return err
	}
	loc := location(token)
	for index := int64(0); index < length.Int64(); index++ {
		expected := element
		if position := supplied + int(index); position < len(parameters)-1 {
			if expected, err = fb.owner.internType(parameters[position].Type); err != nil {
				return err
			}
		}
		if expected != typ.Element {
			return fb.unsupported("spread prepared value whose type differs from its parameter", token)
		}
		at := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(index), Location: loc}, uintType)
		take(fb.result(Operation{Kind: OpArrayExtract, Operands: []ValueID{array.id, at.id}, ArrayActions: []ArrayTransferAction{ArrayActionCopyTrivial},
			ArrayCheckKind: ArrayIndexProvenSafe, ArrayProofKind: ArrayIndexProofConstant, Location: loc}, typ.Element), ArgumentCopyTrivial)
	}
	return nil
}

// lendRuntimePack views a runtime-length source that is the whole pack: a
// received pack, a slice or an owning dynamic array.
// Rules: rules/declarations/functions.md — §§ 29, 35.
func (fb *functionBuilder) lendRuntimePack(source ast.Expression, container sema.Type, element TypeID) (builtValue, error) {
	token := expressionToken(source)
	loc := location(token)
	held, pack, err := fb.packElementSource(source)
	if err != nil {
		return builtValue{}, err
	}
	if pack {
		if held.element != element {
			return builtValue{}, fb.unsupported("spread of a pack whose element type differs from its parameter", token)
		}
		copied := cloneReferenceMetadata(held.facts)
		copied.SourceBorrow = copied.Borrow
		value := fb.newValue(held.value.typ, OwnershipSharedReference, loc)
		fb.emit(Operation{Kind: OpSliceCopyShared, Operands: []ValueID{held.value.id}, Results: []Value{value}, Reference: copied, Location: loc})
		fb.recordReference(value.ID, copied)
		return builtValue{id: value.ID, typ: held.value.typ}, nil
	}
	if container.Element == nil {
		return builtValue{}, fb.unsupported("runtime-length spread source", token)
	}
	viewType, _, err := fb.owner.internSourceSliceType(packViewType(*container.Element))
	if err != nil {
		return builtValue{}, err
	}
	if typ, _ := fb.owner.module.Types.Lookup(viewType); typ.Element != element {
		return builtValue{}, fb.unsupported("spread of a sequence whose element type differs from its parameter", token)
	}
	if container.Kind == sema.SliceType {
		value, facts, err := fb.sliceSourceValue(source)
		if err != nil {
			return builtValue{}, err
		}
		guard, err := fb.validateReference(value, facts, loc)
		if err != nil {
			return builtValue{}, err
		}
		uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
		if err != nil {
			return builtValue{}, err
		}
		length := fb.result(Operation{Kind: OpSliceLength, Operands: []ValueID{value.id}, ReferenceGuard: guard, Location: loc}, uintType)
		derived := cloneReferenceMetadata(facts)
		derived.SourceBorrow = facts.Borrow
		derived.Borrow = packIdentity + uint32(length.id)
		return fb.emitPackView(OpSliceReborrowShared, value, length, element, viewType, derived, guard, nil, loc)
	}
	owner, err := fb.dynamicArrayOwnerPlace(source)
	if err != nil {
		return builtValue{}, err
	}
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, err
	}
	length := fb.result(Operation{Kind: OpDynamicArrayLength, Operands: []ValueID{owner.id}, Location: loc}, uintType)
	facts, known := fb.packSourceReference(owner.id, packIdentity+uint32(length.id))
	if !known {
		return builtValue{}, fb.unsupported("spread of a dynamic array without a resolved storage origin", token)
	}
	return fb.emitPackView(OpSliceBorrowShared, owner, length, element, viewType, facts, 0, nil, loc)
}

// packSourceReference is the record of a view over an already formed Place: a
// lexical borrow of the Place's own storage, or a reborrow of the reference
// the Place was reached through.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 42-46.
func (fb *functionBuilder) packSourceReference(place ValueID, identity uint32) (*ReferenceMetadata, bool) {
	for {
		op, found := fb.producerOf(place)
		if !found {
			return nil, false
		}
		switch op.Kind {
		case OpPlaceField, OpPlaceArrayElement, OpDynamicArrayElementPlace, OpPlaceUnionPayload:
			place = op.Operands[0]
		case OpReferenceDerefPlace:
			source := fb.references[op.Operands[0]]
			if source == nil {
				return nil, false
			}
			derived := cloneReferenceMetadata(source)
			derived.SourceBorrow, derived.Borrow = source.Borrow, identity
			return derived, true
		case OpPlaceValueRoot, OpPlaceStorageRoot, OpPlaceStaticRoot:
			if op.Place == nil || op.Place.Storage == 0 {
				return nil, false
			}
			facts := packReference(identity, sema.ReferenceProvenanceLocal, "lexical-borrow")
			facts.OriginStorages, facts.AddressSpace = []uint32{op.Place.Storage}, op.Place.AddressSpace
			return facts, true
		default:
			return nil, false
		}
	}
}

// producerOf finds the emitted operation that defines a value.
// Rules: rules/compiler/semantic_ir.md — § 60.
func (fb *functionBuilder) producerOf(value ValueID) (Operation, bool) {
	for index := len(fb.fn.Blocks) - 1; index >= 0; index-- {
		operations := fb.fn.Blocks[index].Operations
		for at := len(operations) - 1; at >= 0; at-- {
			for _, result := range operations[at].Results {
				if result.ID == value {
					return operations[at], true
				}
			}
		}
	}
	return Operation{}, false
}

// emitPackView borrows the whole extent of a source as a shared view.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 17, 33-37.
func (fb *functionBuilder) emitPackView(kind OpKind, source, extent builtValue, element, viewType TypeID, facts *ReferenceMetadata, guard ValueID, static *StaticSliceRange, loc Location) (builtValue, error) {
	start, length := fb.newValue(extent.typ, OwnershipImmediate, loc), fb.newValue(extent.typ, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: OpSliceRangeNormalize, Operands: []ValueID{extent.id}, Results: []Value{start, length},
		SliceRange: &SliceRangeMetadata{ProofKind: SliceRangeProofOpenBound}, Location: loc})
	origin := SliceFacts{Element: element, Reference: *cloneReferenceMetadata(facts), RuntimeLength: length.ID, StaticRange: static}
	if kind == OpSliceBorrowShared {
		origin.OriginPlaces = []ValueID{source.id}
	}
	view := fb.newValue(viewType, OwnershipSharedReference, loc)
	fb.emit(Operation{Kind: kind, Operands: []ValueID{source.id, start.ID, length.ID}, Results: []Value{view}, Reference: facts, Slice: &origin, ReferenceGuard: guard, Location: loc})
	fb.recordReference(view.ID, facts)
	return builtValue{id: view.ID, typ: viewType}, nil
}

// storePack stores the evaluated elements in one fixed array of the caller's
// frame and lends the whole of it.
// Rules: rules/declarations/functions.md — §§ 29, 33.
func (fb *functionBuilder) storePack(pack *packArguments, token lexer.Token) (builtValue, error) {
	loc := location(token)
	count := big.NewInt(int64(len(pack.values)))
	array := sema.NewFixedArrayType(pack.element, count)
	arrayType, err := fb.owner.internType(array)
	if err != nil {
		return builtValue{}, locateUnsupportedType(err, token)
	}
	owned := !fb.owner.concreteTriviallyDestructible(pack.element)
	if owned {
		// Every argument is evaluated: the moves into the pack commit now.
		for _, cancel := range fb.pendingArgumentCancels[pack.cancels:] {
			fb.emit(cancel)
		}
		fb.pendingArgumentCancels = fb.pendingArgumentCancels[:pack.cancels]
	}
	op := Operation{Kind: OpArrayConstruct, ArrayElementType: pack.typ, ArrayLength: count.String(), Operands: pack.values, Location: loc}
	for range pack.values {
		op.ArraySegmentKinds = append(op.ArraySegmentKinds, ArraySegmentElement)
		op.ArraySegmentLengths = append(op.ArraySegmentLengths, "1")
		op.ArrayActions = append(op.ArrayActions, ArrayActionConstructDirect)
	}
	value := fb.result(op, arrayType)
	id := fb.nextStorage
	fb.nextStorage++
	fb.fn.Storages = append(fb.fn.Storages, Storage{ID: id, Name: "$pack", Type: arrayType, Mutable: true, Class: StorageLocalAutomatic, AddressTaken: true, Location: loc})
	fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: loc})
	identity := uint32(packIdentity) + uint32(id)
	stored := ownedStorage{storage: id, typ: arrayType,
		place: sema.Place{RootID: sema.PlaceRootID(identity), RootKind: sema.PlaceRootLocal, StorageIdentity: sema.StorageIdentityID(identity)}}
	if owned {
		fb.emit(Operation{Kind: OpOwnInitializePlace, Operands: []ValueID{fb.ownedStoragePlace(stored, token).id, value.id}, Ownership: &OwnershipFacts{}, Location: loc})
		pack.stored = &stored
	} else {
		fb.emit(Operation{Kind: OpStorageInit, Storage: id, Operands: []ValueID{value.id}, Location: loc})
	}
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, err
	}
	viewType, _, err := fb.owner.internSourceSliceType(packViewType(pack.element))
	if err != nil {
		return builtValue{}, err
	}
	extent := fb.result(Operation{Kind: OpConstInt, Integer: count, Location: loc}, uintType)
	facts := packReference(identity, sema.ReferenceProvenanceLocal, "lexical-borrow")
	facts.OriginStorages = []uint32{identity}
	return fb.emitPackView(OpSliceBorrowShared, fb.ownedStoragePlace(stored, token), extent, pack.typ, viewType, facts, 0,
		&StaticSliceRange{Start: big.NewInt(0), EndExclusive: new(big.Int).Set(count)}, loc)
}

// endPack destroys the owned elements of a pack when its invocation ended.
// Rules: rules/declarations/functions.md — § 33; rules/memory/destruction.md — § 9.2.
func (fb *functionBuilder) endPack(pack *packArguments, token lexer.Token) error {
	if pack == nil || pack.stored == nil {
		return nil
	}
	return fb.destroyTemporaries([]pendingTemporary{{typ: sema.NewFixedArrayType(pack.element, big.NewInt(int64(len(pack.values)))), token: token, stored: pack.stored}})
}
