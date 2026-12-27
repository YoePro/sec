package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildArenaCall lowers the Arena operations whose plans are complete
// without a layout or provider: Arena.FromBuffer creation and Reset of a
// borrowed Arena created in the same function. Every other Arena operation
// stays a named package-19 boundary (owned creation: provider catalogs,
// MD-151; Release: P17 ownership termination; nested borrowed Arenas).
// New/Alloc lower on a FromBuffer Arena created here. Implicit destruction
// is the owner's compiler-known-resource cleanup plan.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 10, 36-42, 86-96, 110, 115;
// rules/memory/arena.md — §§ 10, 35-46.
func (fb *functionBuilder) buildArenaCall(call *ast.CallExpression) (builtValue, bool, error) {
	plan, ok := fb.owner.analyzer.ResolvedArenaOperationPlanOf(call)
	if !ok {
		return builtValue{}, false, nil
	}
	token := call.Token
	if member, ok := call.Callee.(*ast.MemberExpression); ok && member.Property != nil {
		token = member.Property.Token
	}
	if fb.owner.maxPackage < arenaLoweringPackage && !fb.nativeOwnedArenaOperation(plan) {
		return builtValue{}, true, fb.unsupported("Arena operations require package 19", token)
	}
	if plan.StateTransition == "" || plan.StateTransition != sema.ArenaStateTransitionOf(plan.Operation) {
		return builtValue{}, true, fb.unsupported("Arena operation without a resolved state transition", token)
	}
	if len(plan.Unresolved) != 0 {
		return builtValue{}, true, fb.unsupported("Arena "+string(plan.Operation)+" with unresolved plan facts ("+plan.Unresolved[0]+")", token)
	}
	switch plan.Operation {
	case sema.ArenaOperationCreate:
		if plan.Constructor == "WithCapacity" || plan.Constructor == "Growable" {
			value, err := fb.buildArenaOwnedCreation(call, plan)
			return value, true, err
		}
		if plan.Constructor != "FromBuffer" {
			return builtValue{}, true, fb.unsupported("owned Arena creation "+plan.Constructor, token)
		}
		value, err := fb.buildArenaFromBuffer(call, plan)
		return value, true, err
	case sema.ArenaOperationReset:
		value, err := fb.buildArenaReset(call, plan)
		return value, true, err
	case sema.ArenaOperationRelease:
		value, err := fb.buildArenaRelease(call, plan)
		return value, true, err
	case sema.ArenaOperationNew, sema.ArenaOperationAlloc:
		value, err := fb.buildArenaAllocation(call, plan)
		return value, true, err
	}
	return builtValue{}, true, fb.unsupported("Arena "+string(plan.Operation), token)
}

// nativeOwnedArenaOperation reports whether BuildOptions.NativeOwnedArena
// admits this Arena operation below package 19: the WithCapacity or Growable
// creation, Reset/Release of an owned or default Arena this function
// created (arena.md § 131(7)), and New of a scalar T (§§ 13, 20, 131(9)).
// Rules: rules/memory/arena.md — §§ 12-13, 20, 35, 43; P19 §§ 111-117.
func (fb *functionBuilder) nativeOwnedArenaOperation(plan sema.ResolvedArenaOperationPlan) bool {
	if !fb.owner.nativeOwnedArena {
		return false
	}
	if plan.Operation == sema.ArenaOperationCreate {
		return plan.Constructor == "WithCapacity" || plan.Constructor == "Growable"
	}
	_, owned := fb.arenaOwned[plan.InvalidationDomain]
	owned = owned || fb.arenaDefaults[plan.InvalidationDomain] || plan.BackingKind == sema.ArenaBackingReceived
	if plan.Operation == sema.ArenaOperationNew {
		// P26-08/P26-16 slice: New[T] of a scalar T yields a dynamic-epoch
		// reference {address, domain, epoch} (layout.md § 22(6)) on an owned
		// Arena created here (fixed, or growable by fresh nonrelocating
		// chunks, arena.md § 13), a growable default (its first backing,
		// § 131(9)), and an Arena received by value or through `ref mut
		// Arena`, whose growth policy is read from the value at run time.
		// Alloc (MD-167) stays a boundary.
		if !nativeArenaNewReferent(plan.ElementType) {
			return false
		}
		_, created := fb.arenaOwned[plan.InvalidationDomain]
		switch plan.BackingKind {
		case "owned":
			return created && (plan.GrowthKind == "fixed" || plan.GrowthKind == "growable-nonrelocating")
		case "none":
			return fb.arenaDefaults[plan.InvalidationDomain] && plan.CapacityPlan == "default-growable-chunks"
		case sema.ArenaBackingReceived, sema.ArenaBackingCallerSupplied:
			return plan.CapacityPlan == plan.BackingKind
		}
		return false
	}
	if plan.BackingKind == sema.ArenaBackingCallerSupplied {
		// P26-07 slice: Reset through an address-only `ref mut Arena`.
		return plan.Operation == sema.ArenaOperationReset
	}
	return owned && (plan.Operation == sema.ArenaOperationReset || plan.Operation == sema.ArenaOperationRelease)
}

// nextArenaState advances the owner state version of a domain created in
// this function: before is the current version, after a fresh successor
// never numbered before in this function.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 121.
func (fb *functionBuilder) nextArenaState(domain sema.InvalidationDomainID) (uint32, uint32, bool) {
	before, known := fb.arenaStates[domain]
	if !known || before == 0 {
		return 0, 0, false
	}
	after := fb.freshArenaState(domain, before)
	fb.arenaStates[domain] = after
	return before, after, true
}

// nextPlannedArenaState numbers the current state and fresh successor after
// checking Sema's transition. Version IDs are representation names; they do not
// decide whether the operation mutates, ends its domain, or advances its epoch.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md §§71–75,121.
func (fb *functionBuilder) nextPlannedArenaState(plan sema.ResolvedArenaOperationPlan) (uint32, uint32, bool) {
	want := sema.ArenaStateTransitionOf(plan.Operation)
	if plan.StateTransition != want || (want != sema.ArenaStateAdvance && want != sema.ArenaStateEnd) {
		return 0, 0, false
	}
	return fb.nextArenaState(plan.InvalidationDomain)
}

// freshArenaState numbers a state version of domain above every version
// numbered so far, including current.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 121.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 121, 139–140.
func (fb *functionBuilder) freshArenaState(domain sema.InvalidationDomainID, current uint32) uint32 {
	if fb.arenaStateHigh == nil {
		fb.arenaStateHigh = map[sema.InvalidationDomainID]uint32{}
	}
	high := max(fb.arenaStateHigh[domain], current)
	fb.arenaStateHigh[domain] = high + 1
	return high + 1
}

// enterDeferArenaStates starts the state-version chain of every Arena domain
// inside a defer region at a fresh version: the body runs at cleanup time,
// after operations the function body builds later, so its first operation
// continues the unknown cleanup-time state rather than the state where the
// defer registered. The returned function restores the body's chain.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 121, 139–140;
// rules/control-flow/defer.md — § 24.
func (fb *functionBuilder) enterDeferArenaStates() func() {
	saved := make(map[sema.InvalidationDomainID]uint32, len(fb.arenaStates))
	for domain, state := range fb.arenaStates {
		saved[domain] = state
		if state != 0 {
			fb.arenaStates[domain] = fb.freshArenaState(domain, state)
		}
	}
	return func() {
		fb.arenaStates = saved
	}
}

// arenaReceiverPlace is the writable Arena Place of a mutating operation: the
// owned local storage of an Arena created in this function, or the referent
// of a `ref mut Arena` parameter (caller-supplied backing, P19-20). A
// parameter domain's first operation starts its state-version chain at the
// function entry.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 87, 106, 113-115.
func (fb *functionBuilder) arenaReceiverPlace(receiver ast.Expression, plan sema.ResolvedArenaOperationPlan, token lexer.Token) (builtValue, bool, error) {
	if place, projected, err := fb.projectedArenaPlace(receiver); projected || err != nil {
		if err == nil {
			fb.startReceivedArenaState(plan.InvalidationDomain)
		}
		return place, err == nil, err
	}
	if plan.BackingKind != sema.ArenaBackingCallerSupplied {
		if place, captured := fb.capturedArenaOwner(receiver); captured {
			return place, true, nil
		}
		owned, stored := fb.ownedStorageOf(receiver)
		if !stored {
			return builtValue{}, false, fb.unsupported("Arena "+string(plan.Operation)+" on an owner without local storage", token)
		}
		if plan.BackingKind == sema.ArenaBackingReceived {
			fb.startReceivedArenaState(plan.InvalidationDomain)
		}
		return fb.ownedStoragePlace(owned, token), true, nil
	}
	holder, named := receiver.(*ast.Identifier)
	if !named {
		return builtValue{}, false, fb.unsupported("Arena "+string(plan.Operation)+" through a ref mut Arena that is not a parameter name", token)
	}
	place, mutable, _, err := fb.derefWholeHolder(holder)
	if err != nil {
		return builtValue{}, false, err
	}
	if !mutable {
		return builtValue{}, false, fmt.Errorf("Arena %s through a shared reference", plan.Operation)
	}
	if fb.arenaStates == nil {
		fb.arenaStates = map[sema.InvalidationDomainID]uint32{}
	}
	if fb.arenaStates[plan.InvalidationDomain] == 0 {
		fb.arenaStates[plan.InvalidationDomain] = 1
	}
	return place, true, nil
}

// arenaBackingFacts transports the resolved canonical storage classification.
// Unknown memory spaces remain absent rather than becoming ordinary storage.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 9-12, 110.
func arenaBackingFacts(plan sema.ResolvedArenaOperationPlan, transition sema.BackingTransitionKind) *BackingMetadata {
	space := ""
	switch plan.MemorySpace {
	case sema.AddressSpaceOrdinary:
		space = string(AddressSpaceOrdinary)
	case sema.AddressSpaceMMIO:
		space = string(AddressSpaceMMIO)
	}
	return &BackingMetadata{
		Domain: uint32(plan.InvalidationDomain), Transition: string(transition),
		Origin: string(plan.StorageOrigin), Relation: string(plan.BackingRelation),
		Authority: string(plan.ReclamationAuthority), Stability: string(plan.AddressStability), Space: space,
	}
}

// buildArenaFromBuffer creates a fixed Arena over the borrowed mutable byte
// slice: a fresh domain, state version 1 and its initial epoch; the slice
// borrow is retained by the Arena until it ends.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 10, 88, 110.
func (fb *functionBuilder) buildArenaFromBuffer(call *ast.CallExpression, plan sema.ResolvedArenaOperationPlan) (builtValue, error) {
	token := call.Token
	if len(call.Arguments) != 1 || len(plan.Parents) > 1 || plan.BackingKind != "borrowed" || plan.InvalidationDomain == 0 || plan.EpochAfter == 0 {
		return builtValue{}, fb.unsupported("Arena.FromBuffer of an incompletely planned or multiply parented backing", token)
	}
	argumentType, typed := fb.owner.analyzer.ResolvedTypeOf(call.Arguments[0])
	if !typed {
		return builtValue{}, fb.unsupported("Arena.FromBuffer backing without a resolved type", token)
	}
	backing, err := fb.arenaBackingSlice(call.Arguments[0], argumentType)
	if err != nil {
		return builtValue{}, err
	}
	facts := fb.references[backing.id]
	slice, _ := fb.owner.module.Types.Lookup(backing.typ)
	if slice.Kind != TypeMutableSlice || !typeHasKind(fb.owner.module.Types, slice.Element, TypeByte) || facts == nil || facts.Borrow == 0 {
		return builtValue{}, fb.unsupported("Arena.FromBuffer backing without a mutable byte-slice borrow", token)
	}
	parent, err := fb.arenaParentOf(backing.id, facts, plan, token)
	if err != nil {
		return builtValue{}, err
	}
	arena := fb.owner.module.Types.InternArena()
	loc := location(token)
	result := fb.newValue(arena, OwnershipOwned, loc)
	fb.emit(Operation{
		Kind: OpArenaCreateBorrowed, Operands: []ValueID{backing.id}, Results: []Value{result}, Location: loc,
		Arena: &ArenaOperationFacts{StateAfter: uint32(plan.StateAfter), EpochAfter: uint32(plan.EpochAfter),
			BackingKind: "borrowed", GrowthKind: "fixed", RetainedBorrow: facts.Borrow, Parent: parent},
		Backing: arenaBackingFacts(plan, sema.BackingTransitionEstablishDomain),
	})
	if fb.arenaBorrows == nil {
		fb.arenaBorrows = map[sema.InvalidationDomainID]uint32{}
	}
	fb.arenaBorrows[plan.InvalidationDomain] = facts.Borrow
	if fb.arenaStates == nil {
		fb.arenaStates = map[sema.InvalidationDomainID]uint32{}
	}
	fb.arenaStates[plan.InvalidationDomain] = uint32(plan.StateAfter)
	return builtValue{id: result.ID, typ: arena}, nil
}

// arenaBackingSlice borrows the whole buffer of Arena.FromBuffer: a written
// slice borrow, `ref mut` of a byte array or a slice, or a mutable slice the
// function received, which is reborrowed as for any other call.
// Rules: rules/memory/arena.md — § 10(1)-(3), (6)-(8); rules/memory/borrowing.md — § 15.3(2)-(3).
func (fb *functionBuilder) arenaBackingSlice(argument ast.Expression, typ sema.Type) (builtValue, error) {
	if sourceSliceType(typ) {
		view, _, err := fb.owner.internSourceSliceType(typ)
		if err != nil {
			return builtValue{}, err
		}
		if _, named := argument.(*ast.Identifier); named {
			return fb.lowerSliceArgument(argument, view)
		}
		return fb.buildExpr(argument, view)
	}
	if typ.Kind == sema.ReferenceType && typ.Element != nil && typ.Element.Kind == sema.ArrayType && typ.Element.Element != nil {
		element, err := fb.owner.internType(*typ.Element.Element)
		if err != nil {
			return builtValue{}, err
		}
		view, err := fb.owner.module.Types.InternSlice(element, true)
		if err != nil {
			return builtValue{}, err
		}
		if value, handled, err := fb.borrowWholeOwner(argument, view); handled {
			return value, err
		}
	}
	sliceType, err := fb.owner.internType(typ)
	if err != nil {
		return builtValue{}, err
	}
	return fb.buildExpr(argument, sliceType)
}

// arenaParentOf transfers the parent dependency of a nested FromBuffer: the
// backing borrow of an allocation from a parent Arena keeps that borrow's
// storage, reference facts and resolved range, and its domain must be the
// one Sema planned as the parent. A backing without Arena provenance has no
// parent (P19-20).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 49-50, 97; rules/memory/arena.md — § 51(2)–(6).
func (fb *functionBuilder) arenaParentOf(backing ValueID, facts *ReferenceMetadata, plan sema.ResolvedArenaOperationPlan, token lexer.Token) (*ArenaParentDependency, error) {
	if facts.Provenance != "arena" {
		if len(plan.Parents) != 0 {
			return nil, fb.unsupported("nested Arena.FromBuffer whose backing borrow lost its Arena provenance", token)
		}
		return nil, nil
	}
	if len(plan.Parents) != 1 || plan.Parents[0].InvalidationDomain != sema.InvalidationDomainID(facts.InvalidationDomain) || len(facts.OriginStorages) != 1 {
		return nil, fb.unsupported("nested Arena.FromBuffer without one planned parent matching its backing borrow", token)
	}
	var bounds *SliceFacts
	for _, block := range fb.fn.Blocks {
		for _, op := range block.Operations {
			for _, result := range op.Results {
				if result.ID == backing {
					bounds = op.Slice
				}
			}
		}
	}
	// A whole reborrow (`bytes[..]`) keeps the complete parent borrow: no
	// range of its own, the runtime length of the parent slice.
	whole := bounds != nil && bounds.StaticRange == nil && bounds.DynamicRange == 0 && bounds.RuntimeLength != 0
	if bounds == nil || !whole && (bounds.StaticRange == nil) == (bounds.DynamicRange == 0) {
		return nil, fb.unsupported("nested Arena.FromBuffer backing without one resolved borrow range", token)
	}
	parent := &ArenaParentDependency{Storage: facts.OriginStorages[0], Reference: *facts, DynamicRange: bounds.DynamicRange, Whole: whole}
	if bounds.StaticRange != nil {
		r := *bounds.StaticRange
		parent.StaticRange = &r
	}
	return parent, nil
}

// buildArenaReset advances the epoch of an Arena held in a local owner
// created in this function, through its writable Place.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 36-42, 94, 115.
func (fb *functionBuilder) buildArenaReset(call *ast.CallExpression, plan sema.ResolvedArenaOperationPlan) (builtValue, error) {
	member, _ := call.Callee.(*ast.MemberExpression)
	token := member.Property.Token
	retained, known := fb.arenaBorrows[plan.InvalidationDomain]
	backing := "borrowed"
	if fb.arenaDefaults[plan.InvalidationDomain] && plan.BackingKind == "none" {
		// MD-136 § 131(7): Reset of an empty default reclaims nothing.
		known, backing = true, "none"
	}
	if plan.BackingKind == sema.ArenaBackingCallerSupplied {
		known, backing, retained = true, sema.ArenaBackingCallerSupplied, 0
	}
	if _, owned := fb.arenaOwned[plan.InvalidationDomain]; owned && plan.BackingKind == "owned" {
		known, backing = true, "owned"
	}
	if plan.BackingKind == sema.ArenaBackingReceived {
		known, backing, retained = true, sema.ArenaBackingReceived, 0
	}
	if plan.DependencyProof == "" || !known || plan.BackingKind != backing || plan.StateTransition != sema.ArenaStateAdvance || plan.EpochBefore == 0 || plan.EpochAfter == plan.EpochBefore {
		return builtValue{}, fb.unsupported("Arena Reset of an Arena neither created in this function nor received by value or reference", token)
	}
	place, ok, err := fb.arenaReceiverPlace(member.Object, plan, token)
	if err != nil || !ok {
		return builtValue{}, err
	}
	if plan.EpochAdvance.Form == "" {
		// MD-140: never an unchecked Reset when the epoch policy is unresolved.
		return builtValue{}, fb.unsupported("Arena Reset without a resolved epoch-advance plan (MD-140)", token)
	}
	stateBefore, stateAfter, numbered := fb.nextPlannedArenaState(plan)
	if !numbered {
		return builtValue{}, fb.unsupported("Arena Reset without a numbered owner state", token)
	}
	reason, _ := diagnostics.PanicReasonByID(plan.EpochAdvance.PanicReason)
	fb.emit(Operation{
		Kind: OpArenaReset, Operands: []ValueID{place.id}, Location: location(token),
		Arena: &ArenaOperationFacts{StateBefore: stateBefore, StateAfter: stateAfter,
			EpochBefore: uint32(plan.EpochBefore), EpochAfter: uint32(plan.EpochAfter),
			BackingKind: backing, GrowthKind: plan.GrowthKind, RetainedBorrow: retained, DependencyProof: plan.DependencyProof,
			ProviderPlan: plan.ProviderPlan,
			EpochAdvance: ArenaEpochAdvanceFacts{Form: string(plan.EpochAdvance.Form), Proof: plan.EpochAdvance.Proof,
				LogicalEpochBits: plan.EpochAdvance.LogicalEpochBits, Exhaustion: string(plan.EpochAdvance.Exhaustion),
				PanicReasonID: uint32(reason.ID), PanicReason: reason.Name}},
		Backing: arenaResetBacking(plan, backing),
	})
	void := fb.owner.module.Types.Intern(Type{Kind: TypeVoid})
	return builtValue{typ: void}, nil
}

// arenaResetBacking is the storage classification of a Reset: borrowed
// backing for FromBuffer, an owned domain without backing for the MD-136
// default.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 115, 166.
func arenaResetBacking(plan sema.ResolvedArenaOperationPlan, backing string) *BackingMetadata {
	facts := arenaBackingFacts(plan, sema.BackingTransitionAdvanceEpoch)
	if backing == "none" {
		facts.Relation, facts.Authority = string(sema.BackingRelationOwned), string(sema.ReclamationNone)
	}
	return facts
}

// buildArenaRelease lowers the explicit terminal Release of an Arena owner
// created by FromBuffer or the MD-136 default in this function: the owner
// moves out of its storage, arena.release consumes it and ends its domain
// (ending the backing loan, or reclaiming nothing for the empty default),
// and the owner's cleanup registration is cancelled so implicit destruction
// never repeats it.
// Rules: rules/memory/arena.md — §§ 43–46, 131(7);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 43–48, 116;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 38, 73, 80.
func (fb *functionBuilder) buildArenaRelease(call *ast.CallExpression, plan sema.ResolvedArenaOperationPlan) (builtValue, error) {
	member, _ := call.Callee.(*ast.MemberExpression)
	token := member.Property.Token
	identifier, named := member.Object.(*ast.Identifier)
	retained, known := fb.arenaBorrows[plan.InvalidationDomain]
	backing := "borrowed"
	if fb.arenaDefaults[plan.InvalidationDomain] && plan.BackingKind == "none" {
		known, backing = true, "none"
	}
	if _, owned := fb.arenaOwned[plan.InvalidationDomain]; owned && plan.BackingKind == "owned" {
		known, backing = true, "owned"
	}
	if plan.BackingKind == sema.ArenaBackingReceived {
		known, backing, retained = true, sema.ArenaBackingReceived, 0
		fb.startReceivedArenaState(plan.InvalidationDomain)
	}
	if !named {
		if place, fieldKnown, err := fb.releasedArenaField(member.Object, plan); err != nil {
			return builtValue{}, err
		} else if fieldKnown && plan.DependencyProof != "" && known && plan.BackingKind == backing && plan.EpochBefore != 0 && plan.EpochAfter == 0 {
			return fb.releaseArenaPlace(place, plan, backing, retained, token)
		}
	}
	if plan.DependencyProof == "" || !named || !known || plan.BackingKind != backing || plan.EpochBefore == 0 || plan.EpochAfter != 0 {
		return builtValue{}, fb.unsupported("Arena Release of an Arena neither created in this function nor received by value", token)
	}
	fact, bound := fb.owner.analyzer.ResolvedBindingOf(identifier)
	if !bound {
		return builtValue{}, fb.unsupported("Arena Release of an owner without a resolved binding", token)
	}
	owned, stored := fb.ownedStorages[fact.ID]
	action, tracked := fb.trackedActions[fact.ID]
	// A Release in a defer body consumes the captured owner through its
	// writable capture Place and cancels the owner's automatic destruction,
	// which runs after the defer (P19 § 139; defer.md § 25).
	captured, inDefer := fb.capturedArenaOwner(identifier)
	if inDefer {
		stored = true
	}
	if !stored || !tracked {
		return builtValue{}, fb.unsupported("Arena Release of an owner without tracked local storage", token)
	}
	if len(fb.owner.analyzer.ResolvedOwnedCleanupCancellationsAt(call.Token.File, call.Token.Line, call.Token.Column)) == 0 {
		return builtValue{}, fb.unsupported("Arena Release without a resolved cleanup cancellation", token)
	}
	place := captured
	if !inDefer {
		place = fb.ownedStoragePlace(owned, token)
	}
	released, err := fb.releaseArenaPlace(place, plan, backing, retained, token)
	if err != nil {
		return builtValue{}, err
	}
	fb.emitAll(fb.ownedCancels(fact.ID, action, "released", false, location(token)))
	fb.emitAll(fb.availabilityEnds(identifier, call.Token))
	return released, nil
}

// releaseArenaPlace moves an Arena out of its Place and ends its domain.
// Rules: rules/memory/arena.md — §§ 43–46; rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 43–48, 116.
func (fb *functionBuilder) releaseArenaPlace(place builtValue, plan sema.ResolvedArenaOperationPlan, backing string, retained uint32, token lexer.Token) (builtValue, error) {
	stateBefore, stateAfter, numbered := fb.nextPlannedArenaState(plan)
	if !numbered {
		return builtValue{}, fb.unsupported("Arena Release without a numbered owner state", token)
	}
	loc := location(token)
	arenaType, _ := fb.owner.module.Types.Lookup(place.typ)
	arena := fb.newValue(arenaType.Element, OwnershipOwned, loc)
	fb.emit(Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{place.id}, Results: []Value{arena}, Ownership: &OwnershipFacts{}, Location: loc})
	facts := arenaBackingFacts(plan, sema.BackingTransitionEndDomain)
	if backing == "none" {
		facts.Relation, facts.Authority = string(sema.BackingRelationOwned), string(sema.ReclamationNone)
	}
	fb.emit(Operation{
		Kind: OpArenaRelease, Operands: []ValueID{arena.ID}, Location: loc,
		Arena: &ArenaOperationFacts{StateBefore: stateBefore, StateAfter: stateAfter,
			EpochBefore: uint32(plan.EpochBefore), BackingKind: backing, GrowthKind: plan.GrowthKind,
			RetainedBorrow: retained, DependencyProof: plan.DependencyProof, ProviderPlan: plan.ProviderPlan},
		Backing: facts,
	})
	void := fb.owner.module.Types.Intern(Type{Kind: TypeVoid})
	return builtValue{typ: void}, nil
}

// releasedArenaField is the Place of an Arena that is a stored field of an
// owned local. The move out of it leaves the rest to the owner's cleanup.
// Rules: rules/memory/arena.md — § 43; rules/memory/destruction.md — § 12.
func (fb *functionBuilder) releasedArenaField(receiver ast.Expression, plan sema.ResolvedArenaOperationPlan) (builtValue, bool, error) {
	member, field := receiver.(*ast.MemberExpression)
	if !field {
		return builtValue{}, false, nil
	}
	root, chain := memberRoot(member)
	if root == nil {
		return builtValue{}, false, nil
	}
	owned, stored := fb.ownedStorageOf(root)
	if !stored {
		return builtValue{}, false, nil
	}
	place, err := fb.storedFieldPlace(owned, root, chain)
	if err != nil {
		return builtValue{}, false, err
	}
	fb.startReceivedArenaState(plan.InvalidationDomain)
	return place, true, nil
}

// projectedArenaPlace is the writable Place of an Arena that is a field or an
// element, or that a reference names: a stored one, or a local alias.
// projected is false for the binding of an owner or of a parameter.
// Rules: rules/memory/arena.md — §§ 4.2, 8, 44, 68; rules/memory/reference_model.md — § 13;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 87, 106.
func (fb *functionBuilder) projectedArenaPlace(receiver ast.Expression) (place builtValue, projected bool, err error) {
	if reference, typed := fb.owner.analyzer.ResolvedTypeOf(receiver); typed && reference.Kind == sema.ReferenceType {
		place, err = fb.referentPlace(receiver)
		return place, true, err
	}
	if name, named := receiver.(*ast.Identifier); named {
		if _, implicit := fb.owner.analyzer.ResolvedImplicitReceiverOf(name); !implicit {
			return builtValue{}, false, nil
		}
	}
	place, _, err = fb.elementPathPlace(receiver, nil)
	return place, true, err
}

// capturedArenaOwner is the writable capture Place through which a defer body
// reaches an Arena owner declared outside it (P19 §§ 139–140).
// Rules: rules/control-flow/defer.md — §§ 9–11.
func (fb *functionBuilder) capturedArenaOwner(receiver ast.Expression) (builtValue, bool) {
	if !fb.inDeferBody {
		return builtValue{}, false
	}
	name, ok := receiver.(*ast.Identifier)
	if !ok {
		return builtValue{}, false
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(name)
	if !ok {
		return builtValue{}, false
	}
	bound, ok := fb.bindings[fact.ID]
	if !ok || bound.capture == 0 || !bound.mutable {
		return builtValue{}, false
	}
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: bound.typ, Mutable: true})
	return builtValue{id: bound.capture, typ: placeType}, true
}

// ownedArenaCreation is the frozen growth kind and provider plan of an
// Arena.WithCapacity/Growable owner created in the current function.
type ownedArenaCreation struct {
	growth, provider string
}

// buildArenaOwnedCreation lowers Arena.WithCapacity(n) and Arena.Growable(n):
// the checked create-owned-fixed/create-growable over the byte request and
// the selected allocation context yields (Arena, failed, AllocationError); the
// fresh owner is published as Ok on the success edge, the failure edge
// builds Err and has acquired nothing (arena.md §§ 12, 13, 29-31; MD-151).
// Rules: rules/memory/arena.md — §§ 12(1)–(10), 13(1)–(7), 29–31;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 10, 111–112.
func (fb *functionBuilder) buildArenaOwnedCreation(call *ast.CallExpression, plan sema.ResolvedArenaOperationPlan) (builtValue, error) {
	token := call.Token
	if member, ok := call.Callee.(*ast.MemberExpression); ok && member.Property != nil {
		token = member.Property.Token
	}
	if len(call.Arguments) != 1 || plan.BackingKind != "owned" || plan.ProviderPlan == "" || plan.CapacityPlan == "" || plan.InvalidationDomain == 0 || plan.EpochAfter == 0 || !plan.Fallible {
		return builtValue{}, fb.unsupported("Arena."+plan.Constructor+" without a resolved owned-backing provider plan", token)
	}
	if fb.allocationContext == nil || !fb.owner.lowersAllocationContexts() {
		return builtValue{}, fb.unsupported("Arena."+plan.Constructor+" without a resolved allocation capability", token)
	}
	resultSema, ok := fb.owner.analyzer.ResolvedTypeOf(call)
	if !ok {
		return builtValue{}, fmt.Errorf("Arena.%s has no resolved result type", plan.Constructor)
	}
	resultType, err := fb.owner.internType(resultSema)
	if err != nil {
		return builtValue{}, err
	}
	errorType, err := fb.owner.internType(plan.ErrorType)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	// The capacity parameter is uint bytes (arena.md §§ 12(2), 13(1)).
	capacityType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, err
	}
	capacity, err := fb.buildExpr(call.Arguments[0], capacityType)
	if err != nil {
		return builtValue{}, err
	}
	loc := location(token)
	kind := OpArenaCreateOwnedFixed
	if plan.Constructor == "Growable" {
		kind = OpArenaCreateGrowable
	}
	arenaType := fb.owner.module.Types.InternArena()
	arena := fb.newValue(arenaType, OwnershipOwned, loc)
	failed := fb.newValue(boolType, OwnershipImmediate, loc)
	allocationError := fb.newValue(errorType, OwnershipImmediate, loc)
	context := *fb.allocationContext
	fb.emit(Operation{
		Kind: kind, Operands: []ValueID{capacity.id}, Results: []Value{arena, failed, allocationError}, Location: loc,
		Arena: &ArenaOperationFacts{StateAfter: uint32(plan.StateAfter), EpochAfter: uint32(plan.EpochAfter),
			BackingKind: "owned", GrowthKind: plan.GrowthKind, ProviderPlan: plan.ProviderPlan, CapacityPlan: plan.CapacityPlan, FailureAtomic: plan.FailureAtomic},
		Backing:           arenaBackingFacts(plan, sema.BackingTransitionEstablishDomain),
		AllocationContext: &context,
	})
	success, failure, join := fb.newBlock(), fb.newBlock(), fb.newBlock()
	failureError := fb.newValue(errorType, OwnershipImmediate, loc)
	failure.Parameters = []Value{failureError}
	joined := fb.newValue(resultType, OwnershipOwned, loc)
	join.Parameters = []Value{joined}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: failure.ID, Arguments: []ValueID{allocationError.ID}}, {Block: success.ID}}, Location: loc})

	fb.current = success
	okResult := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{arena.ID}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{okResult.id}}}, Location: loc})

	fb.current = failure
	errResult := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{failureError.ID}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{errResult.id}}}, Location: loc})

	fb.current = join
	if fb.arenaOwned == nil {
		fb.arenaOwned = map[sema.InvalidationDomainID]ownedArenaCreation{}
	}
	fb.arenaOwned[plan.InvalidationDomain] = ownedArenaCreation{growth: plan.GrowthKind, provider: plan.ProviderPlan}
	if fb.arenaStates == nil {
		fb.arenaStates = map[sema.InvalidationDomainID]uint32{}
	}
	fb.arenaStates[plan.InvalidationDomain] = uint32(plan.StateAfter)
	return builtValue{id: joined.ID, typ: resultType}, nil
}

// startReceivedArenaState numbers the first state version of a domain this
// function received by value: its creator's history is not visible here, so
// the chain starts at 1 like a caller-supplied domain (P19 § 121).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 106, 121.
func (fb *functionBuilder) startReceivedArenaState(domain sema.InvalidationDomainID) {
	if fb.arenaStates == nil {
		fb.arenaStates = map[sema.InvalidationDomainID]uint32{}
	}
	if fb.arenaStates[domain] == 0 {
		fb.arenaStates[domain] = fb.freshArenaState(domain, 0)
	}
}
