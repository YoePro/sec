package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildArenaAllocation lowers Arena New[T]() and Alloc[T](count) on a
// borrowed FromBuffer, owned WithCapacity/Growable or growable default Arena
// created in this function, a received Arena, or through a `ref mut Arena`
// parameter. The checked
// arena.new/arena.alloc yields (candidate, failed, AllocationError); the
// candidate is a dynamic-epoch reference/slice of the current domain epoch
// and is published only on the success edge as Ok, the failure edge builds
// Err. The layout of T comes from the canonical resolver, the default from
// Sema's canonical initialization plan, and the capacity from the fixed
// borrowed backing (arena.md §§ 16-31; P19 §§ 20-35, 113-114).
// Rules: rules/memory/arena.md — §§ 16–31; rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 20–35, 90–93, 113–114.
func (fb *functionBuilder) buildArenaAllocation(call *ast.CallExpression, plan sema.ResolvedArenaOperationPlan) (builtValue, error) {
	member, _ := call.Callee.(*ast.MemberExpression)
	token := member.Property.Token
	retained, known := fb.arenaBorrows[plan.InvalidationDomain]
	callerSupplied := plan.BackingKind == sema.ArenaBackingCallerSupplied
	creation, ownedHere := fb.arenaOwned[plan.InvalidationDomain]
	owned := ownedHere && plan.BackingKind == "owned" && creation.provider == plan.ProviderPlan
	// A growable default created here and a received Arena allocate under
	// their frozen or run-time growth policy (arena.md §§ 14(2), 131(9)).
	owned = owned || plan.BackingKind == "none" && fb.arenaDefaults[plan.InvalidationDomain] && plan.CapacityPlan == "default-growable-chunks" ||
		plan.BackingKind == sema.ArenaBackingReceived && plan.CapacityPlan == sema.ArenaBackingReceived
	if !callerSupplied && !owned && (!known || plan.BackingKind != "borrowed") || !plan.HasResolvedAllocationChecks() || plan.AllocationChecks.OffsetBits != fb.owner.module.PointerWidthBits || plan.Reference == nil || plan.DefaultPlan == "" || plan.CapacityPlan == "" || !plan.Fallible {
		return builtValue{}, fb.unsupported("Arena "+string(plan.Operation)+" outside a FromBuffer, WithCapacity, Growable or growable default Arena created in this function, a received Arena or a ref mut Arena parameter", token)
	}
	place, ok, err := fb.arenaReceiverPlace(member.Object, plan, token)
	if err != nil || !ok {
		return builtValue{}, err
	}
	resultSema, ok := fb.owner.analyzer.ResolvedTypeOf(call)
	if !ok {
		return builtValue{}, fmt.Errorf("Arena %s has no resolved result type", plan.Operation)
	}
	resultType, err := fb.owner.internType(resultSema)
	if err != nil {
		return builtValue{}, err
	}
	candidateType, err := fb.owner.internType(plan.SuccessType)
	if err != nil {
		return builtValue{}, err
	}
	// The Result names the element with its resolved width (a C scalar's is the
	// target's), so its payload type is the candidate's.
	if result, ok := fb.owner.module.Types.Lookup(resultType); ok && result.Kind == TypeResult {
		candidateType = result.Success
	}
	errorType, err := fb.owner.internType(plan.ErrorType)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	operands := []ValueID{place.id}
	if plan.Operation == sema.ArenaOperationAlloc {
		// The count is a uint element count, also for a literal whose own
		// type is the untyped-integer default (arena.md § 18).
		countType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
		if err != nil {
			return builtValue{}, err
		}
		count, err := fb.buildExpr(call.Arguments[0], countType)
		if err != nil {
			return builtValue{}, err
		}
		operands = append(operands, count.id)
	}
	stateBefore, stateAfter, numbered := fb.nextPlannedArenaState(plan)
	if !numbered {
		return builtValue{}, fb.unsupported("Arena "+string(plan.Operation)+" without a numbered owner state", token)
	}
	loc := location(token)
	kind := OpArenaNew
	if plan.Operation == sema.ArenaOperationAlloc {
		kind = OpArenaAlloc
	}
	candidate := fb.newValue(candidateType, OwnershipMutableReference, loc)
	failed := fb.newValue(boolType, OwnershipImmediate, loc)
	allocationError := fb.newValue(errorType, OwnershipImmediate, loc)
	metadata := referenceMetadataOf(*plan.Reference)
	fb.emit(Operation{
		Kind: kind, Operands: operands, Results: []Value{candidate, failed, allocationError}, Location: loc,
		Arena: &ArenaOperationFacts{
			StateBefore: stateBefore, StateAfter: stateAfter,
			EpochBefore: uint32(plan.EpochBefore), EpochAfter: uint32(plan.EpochAfter),
			BackingKind: plan.BackingKind, GrowthKind: plan.GrowthKind, RetainedBorrow: retained,
			CapacityPlan: plan.CapacityPlan, DefaultPlan: plan.DefaultPlan, ProviderPlan: plan.ProviderPlan,
			LayoutPlan:    arenaLayoutPlan(plan.ElementLayout),
			FailureAtomic: plan.FailureAtomic,
		},
		Backing:   arenaBackingFacts(plan, sema.BackingTransitionNone),
		Reference: metadata,
	})
	success, failure, join := fb.newBlock(), fb.newBlock(), fb.newBlock()
	failureError := fb.newValue(errorType, OwnershipImmediate, loc)
	failure.Parameters = []Value{failureError}
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	join.Parameters = []Value{joined}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: failure.ID, Arguments: []ValueID{allocationError.ID}}, {Block: success.ID}}, Location: loc})

	fb.current = success
	fb.recordReference(candidate.ID, metadata)
	if err := fb.writeNativeArenaDefault(plan, candidate, metadata, loc); err != nil {
		return builtValue{}, err
	}
	okResult := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{candidate.ID}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{okResult.id}}}, Location: loc})

	fb.current = failure
	errResult := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{failureError.ID}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{errResult.id}}}, Location: loc})

	fb.current = join
	fb.recordOkReference(joined.ID, metadata)
	return builtValue{id: joined.ID, typ: resultType}, nil
}

// recordOkReference records the facts of the reference a Result carries as its
// success value; unwrapping it states them.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 35, 151.
func (fb *functionBuilder) recordOkReference(result ValueID, metadata *ReferenceMetadata) {
	if fb.okReferences == nil {
		fb.okReferences = map[ValueID]*ReferenceMetadata{}
	}
	fb.okReferences[result] = metadata
}

// writeNativeArenaDefault completes the canonical initialization of a native
// Arena.New[T] whose default is not all-zero bytes: the native allocation
// only zeroes the storage, so the canonical default value is written through
// the fresh reference (validated against its own epoch) before the
// reference is published (arena.md §§ 19, 24-25; default_values.md).
// Rules: rules/memory/arena.md — §§ 19, 24-25; rules/types/default_values.md — §§ 20-23.
func (fb *functionBuilder) writeNativeArenaDefault(plan sema.ResolvedArenaOperationPlan, candidate Value, metadata *ReferenceMetadata, loc Location) error {
	if !fb.owner.nativeOwnedArena || plan.Operation != sema.ArenaOperationNew || plan.ElementDefault == nil || arenaDefaultIsZero(*plan.ElementDefault) {
		return nil
	}
	reference := builtValue{id: candidate.ID, typ: candidate.Type}
	guard, err := fb.validateReference(reference, metadata, loc)
	if err != nil {
		return err
	}
	refType, ok := fb.owner.module.Types.Lookup(candidate.Type)
	if !ok || refType.Kind != TypeReference {
		return fmt.Errorf("Arena New result is not a reference")
	}
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: refType.Element, Mutable: refType.Mutable})
	place := fb.placeResult(Operation{Kind: OpReferenceDerefPlace, Operands: []ValueID{candidate.ID}, Reference: metadata, ReferenceGuard: guard, Location: loc}, placeType)
	value, err := fb.buildResolvedDefault(plan.ElementType, *plan.ElementDefault, loc)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpPlaceWrite, Operands: []ValueID{place.id, value.id}, Location: loc})
	return nil
}

// arenaLayoutPlan names the resolved element layout: the canonical type
// identity, its size and alignment in bytes, and the plan key it holds under.
// Rules: rules/memory/layout.md — § 47.5; rules/memory/arena.md — §§ 16–17.
func arenaLayoutPlan(layout *sema.ArenaElementLayout) string {
	return fmt.Sprintf("resolved:%s:size=%s:align=%s:plan=%s", layout.TypeIdentity, layout.SizeBytes, layout.AlignBytes, layout.PlanKey)
}

// buildArenaDefault lowers the MD-136 default creation: an owned Arena with a
// fresh domain, its initial epoch, state version 1, no backing, zero
// capacity and the provider plan frozen by Sema ("absent", or the interim
// hosted mapping pending MD-151). It allocates nothing and cannot fail.
// Rules: rules/memory/arena.md — §§ 131(1)–(5), 131(8)–(15);
// rules/mlir/packages/sec-mlir-dialect_package19.md — § 166.
func (fb *functionBuilder) buildArenaDefault(literal *ast.StructLiteral, plan sema.ResolvedArenaOperationPlan) (builtValue, error) {
	// BuildOptions.NativeOwnedArena admits the empty default natively too.
	if fb.owner.maxPackage < arenaLoweringPackage && !fb.owner.nativeOwnedArena {
		return builtValue{}, fb.unsupported("Arena operations require package 19", literal.Token)
	}
	if plan.StateTransition != sema.ArenaStateEstablish || plan.Constructor != sema.ArenaDefaultConstructor || plan.InvalidationDomain == 0 || plan.EpochAfter == 0 || len(plan.Unresolved) != 0 {
		return builtValue{}, fb.unsupported("default Arena creation with unresolved plan facts", literal.Token)
	}
	arena := fb.owner.module.Types.InternArena()
	loc := location(literal.Token)
	result := fb.newValue(arena, OwnershipOwned, loc)
	fb.emit(Operation{
		Kind: OpArenaCreateDefault, Results: []Value{result}, Location: loc,
		Arena: &ArenaOperationFacts{StateAfter: uint32(plan.StateAfter), EpochAfter: uint32(plan.EpochAfter),
			BackingKind: "none", GrowthKind: plan.GrowthKind, CapacityPlan: plan.CapacityPlan, ProviderPlan: plan.ProviderPlan},
		Backing: arenaBackingFacts(plan, sema.BackingTransitionEstablishDomain),
	})
	if fb.arenaStates == nil {
		fb.arenaStates = map[sema.InvalidationDomainID]uint32{}
	}
	fb.arenaStates[plan.InvalidationDomain] = uint32(plan.StateAfter)
	if fb.arenaDefaults == nil {
		fb.arenaDefaults = map[sema.InvalidationDomainID]bool{}
	}
	fb.arenaDefaults[plan.InvalidationDomain] = true
	if fb.arenaDefaultProviders == nil {
		fb.arenaDefaultProviders = map[sema.InvalidationDomainID]string{}
	}
	fb.arenaDefaultProviders[plan.InvalidationDomain] = plan.ProviderPlan
	return builtValue{id: result.ID, typ: arena}, nil
}
