package semantic

import (
	"fmt"
	"slices"
	"sort"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/sema"
)

// buildDefer lowers an executed defer statement to cleanup.defer-register with an
// isolated body region. Captures are Places, never copies: an immutable binding
// through a read-only value root, a mutable one through its storage, so the body
// observes the value when it runs. Each execution registers one instance, and
// cleanup.run-function runs them in reverse order at the function's exits.
// Rules: rules/control-flow/defer.md — §§9–11; rules/mlir/lowering-versions/sec_mlir_lowering_v13.md — §§13–14;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§41–44,74,77; rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56, 58 (allocation context input).
func (fb *functionBuilder) buildDefer(stmt *ast.DeferStatement) error {
	plan, ok := fb.owner.analyzer.ResolvedDeferPlanOf(stmt)
	if !ok || fb.owner.maxPackage < ownershipLoweringPackage && !fb.owner.nativeDefer {
		return fb.unsupported("defer without a resolved plan", stmt.Token)
	}
	if fb.inDeferBody {
		return fb.unsupported("defer inside a defer body", stmt.Token)
	}
	if fb.owner.maxPackage < ownershipLoweringPackage && len(fb.loops) != 0 {
		// The native track keeps one registration flag per defer; a loop
		// registers one instance per iteration (defer.md § 13).
		return fb.unsupported("defer inside a loop (one registration instance per iteration)", stmt.Token)
	}
	if fb.owner.maxPackage < ownershipLoweringPackage {
		// Captures are Places, which the native track represents only for
		// schema-20 aggregates (P24 representation lowering, P26 references).
		for _, capture := range plan.Captures {
			if capture.Binding != 0 {
				return fb.unsupported("defer capturing a local binding (native Places of scalar locals)", capture.Use)
			}
		}
	}
	if body, ok := fb.cleanupPlan(); !ok || len(body.Registrations) == 0 {
		return fb.unsupported("defer without a resolved cleanup plan", stmt.Token)
	}
	scope, found := fb.deferRegistrationScope(plan)
	if !found {
		return fb.unsupported("defer without a resolved cleanup registration", stmt.Token)
	}
	loc := location(stmt.Token)
	var operands []ValueID
	var parameters []Value
	saved := map[sema.BindingID]binding{}
	savedOwners := map[sema.BindingID]ownedStorage{}
	for _, capture := range plan.Captures {
		if capture.Binding == 0 {
			continue
		}
		if _, seen := saved[capture.Binding]; seen {
			continue
		}
		// A reference holder the body passes on is captured like one it
		// dereferences: through its referent Place (P17-41). A value that only
		// contains a reference is captured whole.
		holder := false
		if bound, known := fb.bindings[capture.Binding]; known {
			typ, ok := fb.owner.module.Types.Lookup(bound.typ)
			holder = ok && (typ.Kind == TypeReference || typ.Kind == TypeSharedSlice || typ.Kind == TypeMutableSlice)
		}
		if holder {
			operand, parameter, err := fb.captureReferenceHolder(capture, loc, saved)
			if err != nil {
				return err
			}
			operands = append(operands, operand)
			parameters = append(parameters, parameter)
			continue
		}
		if capture.Kind != sema.DeferCaptureValueUse && capture.Kind != sema.DeferCaptureReferenceHolder {
			return fb.unsupported("defer capture of kind "+string(capture.Kind), capture.Use)
		}
		bound, known := fb.bindings[capture.Binding]
		// An owned value is captured as a Place like any other: the defer reads
		// it when it runs, before the owner's own cleanup, which registered
		// earlier (destruction.md § 8; defer.md §§ 9–11).
		_, tracked := fb.trackedActions[capture.Binding]
		if !known || !tracked && !fb.storageAllowed(bound.typ) {
			return fb.unsupported("defer capturing a value that needs destruction", capture.Use)
		}
		// An owner of an inner scope registered in the function scope so that it
		// outlives its scope until the defer runs (markDeferReadOwners). In a
		// loop each registration would need its own instance (defer.md §§ 8, 13).
		if root, ok := fb.cleanupPlan(); tracked && ok && fb.trackedScopes[capture.Binding] != root.Root {
			return fb.unsupported("defer reading an owned value registered outside the function scope", capture.Use)
		}
		// Loop storage a defer reads becomes a per-declaration instance that
		// outlives its iteration until this registration has run, so each
		// registration reads its own iteration's instance (defer.md §§ 8, 13).
		fb.markDeferInstance(bound.storage)
		root := capture.Place
		root.Projections = nil
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: bound.typ, Mutable: bound.storage != 0})
		var place builtValue
		if bound.storage != 0 {
			fb.markStorageAddressTaken(bound.storage)
			place = fb.placeResult(Operation{Kind: OpPlaceStorageRoot, Storage: bound.storage, Place: placeMetadataOf(root), Location: loc}, placeType)
		} else {
			place = fb.placeResult(Operation{Kind: OpPlaceValueRoot, Operands: []ValueID{bound.value}, Place: placeMetadataOf(root), Location: loc}, placeType)
		}
		if tracked {
			if fb.deferCaptured == nil {
				fb.deferCaptured = map[sema.BindingID]bool{}
			}
			fb.deferCaptured[capture.Binding] = true
		}
		operands = append(operands, place.id)
		parameter := fb.newValue(placeType, OwnershipCompilerTemporary, loc)
		parameters = append(parameters, parameter)
		saved[capture.Binding] = bound
		fb.bindings[capture.Binding] = binding{typ: bound.typ, capture: parameter.ID, mutable: bound.storage != 0}
		if owned, stored := fb.ownedStorages[capture.Binding]; stored {
			savedOwners[capture.Binding] = owned
			owned.capture = parameter.ID
			fb.ownedStorages[capture.Binding] = owned
		}
	}
	if place, parameter, leave, records := fb.captureTestState(stmt, loc); records {
		operands = append(operands, place)
		parameters = append(parameters, parameter)
		defer leave()
	}
	// A body requiring ambient allocation context receives the active one as
	// its first, hidden region input, as a synchronous callee would
	// (P19 §§ 56, 58).
	// A call through a function value forwards the context without requiring
	// one, so such a body takes the input when it turns out to use it.
	outerContext := fb.allocationContext
	var context Value
	required := false
	if outerContext != nil {
		required = fb.owner.analyzer.RequiresAllocationContextAt(stmt.Token)
		context = fb.newValue(fb.owner.module.Types.InternAllocationContext(), OwnershipCompilerTemporary, loc)
		fb.allocationContext = &AllocationContextFacts{Value: context.ID, Origin: ContextPropagated}
	}
	restore := func() {
		for id, bound := range saved {
			fb.bindings[id] = bound
		}
		for id, owned := range savedOwners {
			fb.ownedStorages[id] = owned
		}
		fb.allocationContext = outerContext
	}
	storagesBefore := map[StorageID]bool{}
	for _, storage := range fb.fn.Storages {
		storagesBefore[storage.ID] = true
	}
	outerBlocks, outerCurrent, outerLoops, outerRecords, outerMatches, outerExpressions := fb.fn.Blocks, fb.current, fb.loops, fb.fn.Loops, fb.fn.Matches, fb.fn.BlockExpressions
	fb.fn.Blocks, fb.loops, fb.fn.Loops, fb.fn.Matches, fb.fn.BlockExpressions, fb.inDeferBody = nil, nil, nil, nil, nil, true
	outerNextLoop := fb.nextLoop
	fb.nextLoop = 1 // the region numbers its own loop records
	if body, ok := fb.owner.analyzer.ResolvedDeferBodyCleanupPlanOf(stmt); ok {
		fb.bodyCleanupPlan = &body
	}
	entry := fb.newBlock()
	entry.Parameters = parameters
	fb.current = entry
	restoreArenaStates := fb.enterDeferArenaStates()
	defer restoreArenaStates()
	// A captured dynamic-epoch holder is read out of its Place when the body
	// starts; each use then validates it against the current epoch.
	captured := make([]sema.BindingID, 0, len(saved))
	for id := range saved {
		captured = append(captured, id)
	}
	sort.Slice(captured, func(i, j int) bool { return captured[i] < captured[j] })
	for _, id := range captured {
		held := fb.bindings[id]
		if held.holderCapture == 0 {
			continue
		}
		reference := fb.newValue(held.typ, OwnershipSharedReference, loc)
		if typ, ok := fb.owner.module.Types.Lookup(held.typ); ok && typ.Mutable {
			reference.Ownership = OwnershipMutableReference
		}
		facts := cloneReferenceMetadata(held.holderMetadata)
		fb.emit(Operation{Kind: OpPlaceRead, Operands: []ValueID{held.holderCapture}, Results: []Value{reference}, PlaceReadMode: PlaceReadHolder, Reference: facts, Location: loc})
		fb.recordReference(reference.ID, facts)
		fb.bindings[id] = binding{value: reference.ID, typ: held.typ}
	}
	err := fb.buildScope(stmt.Body)
	if err == nil && fb.current != nil {
		fb.emit(Operation{Kind: OpCleanupDeferYield, Cleanup: &CleanupFacts{}, Location: loc})
	}
	if err == nil && fb.bodyCleanupPlan != nil {
		err = fb.verifyCleanupExitsEmitted(*fb.bodyCleanupPlan)
	}
	fb.bodyCleanupPlan = nil
	region := &Region{Entry: entry.ID, Blocks: fb.fn.Blocks, Loops: fb.fn.Loops, Matches: fb.fn.Matches, BlockExpressions: fb.fn.BlockExpressions}
	if outerContext != nil && (required || usesValue(region.Blocks, context.ID)) {
		operands = append([]ValueID{outerContext.Value}, operands...)
		entry.Parameters = append([]Value{context}, entry.Parameters...)
	}
	if err == nil {
		err = fb.requireIsolatedDeferBody(region, stmt, storagesBefore)
	}
	fb.fn.Blocks, fb.current, fb.loops, fb.fn.Loops, fb.fn.Matches, fb.fn.BlockExpressions, fb.inDeferBody = outerBlocks, outerCurrent, outerLoops, outerRecords, outerMatches, outerExpressions, false
	fb.nextLoop = outerNextLoop
	restore()
	if err != nil {
		return err
	}
	fb.cleanupOrdinal++
	fb.emit(Operation{Kind: OpCleanupDeferRegister, Operands: operands, Region: region, Cleanup: &CleanupFacts{
		Action: uint32(plan.Identity.Action), Scope: scope, Ordinal: fb.cleanupOrdinal, Defer: uint32(plan.Identity.Defer),
		DeferredEffects: deferredEffectFacts(plan),
	}, Location: loc})
	return nil
}

// usesValue reports whether an operation of blocks, or of a region nested in
// one, takes value as an operand or edge argument.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56, 58.
func usesValue(blocks []*Block, value ValueID) bool {
	for _, block := range blocks {
		for _, op := range block.Operations {
			if slices.Contains(op.Operands, value) {
				return true
			}
			for _, successor := range op.Successors {
				if slices.Contains(successor.Arguments, value) {
					return true
				}
			}
			if op.Region != nil && usesValue(op.Region.Blocks, value) {
				return true
			}
		}
	}
	return false
}

// requireIsolatedDeferBody names a body that reached a value or storage outside its
// captures, for example through a form Sema does not publish as a capture yet.
func (fb *functionBuilder) requireIsolatedDeferBody(region *Region, stmt *ast.DeferStatement, storagesBefore map[StorageID]bool) error {
	defined := map[ValueID]bool{}
	for _, block := range region.Blocks {
		for _, parameter := range block.Parameters {
			defined[parameter.ID] = true
		}
		for _, op := range block.Operations {
			for _, result := range op.Results {
				defined[result.ID] = true
			}
		}
	}
	for _, block := range region.Blocks {
		for _, op := range block.Operations {
			for _, operand := range op.Operands {
				if !defined[operand] {
					return fb.unsupported("defer body using an outer value that is not a resolved capture", stmt.Token)
				}
			}
			if op.Storage != 0 && storagesBefore[op.Storage] {
				return fb.unsupported("defer body using outer storage that is not a resolved capture", stmt.Token)
			}
		}
	}
	return nil
}

// deferRegistrationScope is the lexical scope Sema registered this defer site in.
func (fb *functionBuilder) deferRegistrationScope(plan sema.ResolvedDeferPlan) (uint32, bool) {
	cleanup, ok := fb.cleanupPlan()
	if !ok {
		return 0, false
	}
	for _, registration := range cleanup.Registrations {
		if registration.Action == plan.Identity.Action {
			return uint32(registration.Scope), true
		}
	}
	return 0, false
}

func (fb *functionBuilder) markStorageAddressTaken(id StorageID) {
	for index := range fb.fn.Storages {
		if fb.fn.Storages[index].ID == id {
			fb.fn.Storages[index].AddressTaken = true
		}
	}
}

// readCapturedField reads a copy-trivial stored field, possibly nested, of a
// value a defer body captured, through its Place, never copying the whole value.
func (fb *functionBuilder) readCapturedField(member *ast.MemberExpression, plan sema.ResolvedStructMemberPlan) (builtValue, bool, error) {
	root, chain := memberRoot(member)
	if root == nil {
		return builtValue{}, false, nil
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(root)
	if !ok {
		return builtValue{}, false, nil
	}
	bound, ok := fb.bindings[fact.ID]
	if !ok || bound.capture == 0 {
		return builtValue{}, false, nil
	}
	place := builtValue{id: bound.capture}
	var fieldType TypeID
	for _, step := range chain {
		field, resolved := fb.owner.analyzer.ResolvedStructMemberOf(step)
		if !resolved || field.Kind != sema.MemberStoredField {
			return builtValue{}, true, fb.unsupported("defer body reading an unresolved captured field", step.Token)
		}
		var err error
		if fieldType, err = fb.owner.internType(field.MemberType); err != nil {
			return builtValue{}, true, err
		}
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: fieldType, Mutable: bound.mutable})
		place = fb.placeResult(Operation{Kind: OpPlaceField, Operands: []ValueID{place.id}, StructField: StructFieldID(field.FieldID), Location: location(step.Token)}, placeType)
	}
	return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: location(member.Token)}, fieldType), true, nil
}

// markDeferReadOwners records the bindings the function's defers read, before
// the body is built, so their owners can register in the function scope.
func (fb *functionBuilder) markDeferReadOwners(body *ast.BlockStatement) {
	_ = walk.Inspect(body, func(node any) error {
		stmt, ok := node.(*ast.DeferStatement)
		if !ok {
			return nil
		}
		plan, ok := fb.owner.analyzer.ResolvedDeferPlanOf(stmt)
		if !ok {
			return nil
		}
		for _, capture := range plan.Captures {
			if capture.Binding == 0 {
				continue
			}
			if fb.deferReadOwners == nil {
				fb.deferReadOwners = map[sema.BindingID]bool{}
			}
			fb.deferReadOwners[capture.Binding] = true
		}
		return nil
	})
}

// markDeferInstance gives a storage declared in a loop one instance for each
// declaration a defer reads.
// Rules: rules/control-flow/defer.md — §§ 8, 13.
func (fb *functionBuilder) markDeferInstance(storage StorageID) {
	if storage == 0 || !fb.loopStorages[storage] {
		return
	}
	for index := range fb.fn.Storages {
		if fb.fn.Storages[index].ID == storage {
			fb.fn.Storages[index].DeferInstance = true
		}
	}
}

// captureReferenceHolder captures a reference holder for a defer body. A
// `ref mut` reference is never copied into the region: the holder is
// dereferenced once where the defer registers, and the body uses the
// referent Place with the reference's authority and facts. Only a proven
// reference is captured this way; a dynamic-epoch reference must be
// validated when the defer runs: the body reads the holder out of its Place
// there. Lowering refuses that form inside a loop, where the epoch is lost.
// Rules: rules/control-flow/defer.md — §§ 9–11; rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 41–44.
func (fb *functionBuilder) captureReferenceHolder(capture sema.ResolvedDeferCapture, loc Location, saved map[sema.BindingID]binding) (ValueID, Value, error) {
	bound, known := fb.bindings[capture.Binding]
	if !known || bound.capture != 0 || bound.referent != 0 {
		return 0, Value{}, fb.unsupported("defer capturing a reference holder without a value", capture.Use)
	}
	refType, typed := fb.owner.module.Types.Lookup(bound.typ)
	slice := typed && (refType.Kind == TypeSharedSlice || refType.Kind == TypeMutableSlice)
	if bound.storage != 0 {
		// No assignment may rebind the holder while the defer needs it, so its
		// storage still names the reference when the body runs.
		root := capture.Place
		root.Projections = nil
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: bound.typ, Mutable: true})
		fb.markDeferInstance(bound.storage)
		fb.markStorageAddressTaken(bound.storage)
		place := fb.placeResult(Operation{Kind: OpPlaceStorageRoot, Storage: bound.storage, Place: placeMetadataOf(root), Location: loc}, placeType)
		parameter := fb.newValue(placeType, OwnershipCompilerTemporary, loc)
		saved[capture.Binding] = bound
		fb.bindings[capture.Binding] = binding{typ: bound.typ, holderPlace: parameter.ID}
		return place.id, parameter, nil
	}
	metadata, ok := fb.references[bound.value]
	if !ok && (slice || typed && refType.Kind == TypeReference) {
		// An Arena allocation unwrapped by try has no facts of its own: its
		// uses read it with Sema's facts (package15 § 101), so the body reads
		// it out of the captured holder Place at each use.
		root := capture.Place
		root.Projections = nil
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: bound.typ})
		place := fb.placeResult(Operation{Kind: OpPlaceValueRoot, Operands: []ValueID{bound.value}, Place: placeMetadataOf(root), Location: loc}, placeType)
		parameter := fb.newValue(placeType, OwnershipCompilerTemporary, loc)
		saved[capture.Binding] = bound
		fb.bindings[capture.Binding] = binding{typ: bound.typ, holderPlace: parameter.ID}
		return place.id, parameter, nil
	}
	if !ok {
		return 0, Value{}, fb.unsupported("defer capturing a reference holder without lowered reference facts", capture.Use)
	}
	ok = typed
	if !ok || refType.Kind != TypeReference && !slice {
		return 0, Value{}, fb.unsupported("defer capturing a reference holder that is not a reference value", capture.Use)
	}
	// A slice holder, such as an Arena allocation, has no single referent
	// Place: like a dynamic-epoch holder, the defer captures the holder's own
	// Place and reads it when the body runs, so each element access checks the
	// view's facts then (P19 § 140: the dependent use runs before Release).
	if metadata.Validity == ReferenceDynamicEpoch || slice {
		// A dynamic-epoch holder is validated when the body runs: the defer
		// captures the holder's own Place and the body reads the holder out
		// of it on entry, so every use validates its current epoch then
		// (defer.md §§ 9–11; reference_semantics generation rules).
		root := capture.Place
		root.Projections = nil
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: bound.typ})
		place := fb.placeResult(Operation{Kind: OpPlaceValueRoot, Operands: []ValueID{bound.value}, Place: placeMetadataOf(root), Location: loc}, placeType)
		parameter := fb.newValue(placeType, OwnershipCompilerTemporary, loc)
		saved[capture.Binding] = bound
		fb.bindings[capture.Binding] = binding{typ: bound.typ, holderCapture: parameter.ID, holderMetadata: metadata}
		return place.id, parameter, nil
	}
	if metadata.Validity != ReferenceProven {
		return 0, Value{}, fb.unsupported("defer capturing a reference holder of unknown validity", capture.Use)
	}
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: refType.Element, Mutable: refType.Mutable})
	place := fb.placeResult(Operation{Kind: OpReferenceDerefPlace, Operands: []ValueID{bound.value}, Reference: metadata, Location: loc}, placeType)
	parameter := fb.newValue(placeType, OwnershipCompilerTemporary, loc)
	saved[capture.Binding] = bound
	fb.bindings[capture.Binding] = binding{typ: bound.typ, referent: parameter.ID, referentType: placeType, referentMutable: refType.Mutable, referentMetadata: metadata}
	return place.id, parameter, nil
}

// capturedReferent returns the referent Place of a reference holder a defer
// body captured.
func (fb *functionBuilder) capturedReferent(holder *ast.Identifier) (builtValue, bool, *ReferenceMetadata, bool) {
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(holder)
	if !ok {
		return builtValue{}, false, nil, false
	}
	held, ok := fb.bindings[fact.ID]
	if !ok || held.referent == 0 {
		return builtValue{}, false, nil, false
	}
	return builtValue{id: held.referent, typ: held.referentType}, held.referentMutable, held.referentMetadata, true
}

// verifyHolderReads keeps a holder read out of a defer capture a reference
// holder: it is validated, dereferenced, reborrowed, copied when shared or
// compared, and never escapes as an ordinary value (P17-41). Only a mutable
// slice in a field of an aggregate value may be moved out.
// Rules: rules/compiler/semantic_ir.md — § 45(12c); rules/memory/copy_move.md — § 4.
func verifyHolderReads(types *TypeTable, fn *Function) error {
	holders := map[ValueID]bool{}
	storageRoots := map[ValueID]bool{}
	// A mutable slice may be moved out of a field of an aggregate that the
	// function holds as a value: no other Place names that aggregate.
	valueFields := map[ValueID]bool{}
	movable := map[ValueID]bool{}
	// A capture of mutable storage names whatever that storage holds.
	mutablePlace := func(value Value) {
		if place, ok := types.Lookup(value.Type); ok && place.Kind == TypePlace && place.Mutable {
			storageRoots[value.ID] = true
		}
	}
	for _, parameter := range fn.Parameters {
		mutablePlace(parameter.Value)
	}
	var walk func(blocks []*Block) error
	walk = func(blocks []*Block) error {
		for _, block := range blocks {
			for _, parameter := range block.Parameters {
				mutablePlace(parameter)
			}
			for _, op := range block.Operations {
				// Any Place an operation forms (storage, value root or a
				// projection of one) may hold a proven holder; only a captured
				// value root is restricted to dynamic-epoch holders.
				if len(op.Results) == 1 && op.Kind != OpPlaceRead {
					storageRoots[op.Results[0].ID] = true
				}
				if len(op.Results) == 1 && (op.Kind == OpPlaceValueRoot || op.Kind == OpPlaceField && valueFields[op.Operands[0]]) {
					valueFields[op.Results[0].ID] = true
				}
				if op.Kind == OpPlaceRead && op.PlaceReadMode == PlaceReadHolder && len(op.Results) == 1 {
					holders[op.Results[0].ID] = true
					movable[op.Results[0].ID] = valueFields[op.Operands[0]]
					// A captured value root holds only a dynamic-epoch holder;
					// a proven holder is read from its mutable storage. A
					// bounded view has no single referent Place, so a defer
					// captures its holder whatever its validity.
					held, _ := types.Lookup(op.Results[0].Type)
					view := held.Kind == TypeSharedSlice || held.Kind == TypeMutableSlice
					if op.Reference != nil && !view && op.Reference.Validity != ReferenceDynamicEpoch && !storageRoots[op.Operands[0]] {
						return fmt.Errorf("place.read holder of a proven reference from a capture; a defer captures only a dynamic-epoch reference holder")
					}
				}
			}
		}
		for _, block := range blocks {
			for _, op := range block.Operations {
				allowed := false
				switch op.Kind {
				case OpReferenceIsValid, OpReferenceDerefPlace, OpReferenceReborrowShared, OpReferenceReborrowMutable, OpReferenceCopyShared, OpReferenceCompare,
					OpSliceLength, OpSliceDataPointer, OpSliceFill, OpSliceIndexInBounds, OpSliceElementPlace, OpSliceReborrowShared, OpSliceReborrowMutable, OpSliceCopyShared,
					OpStringViewByteLength, OpStringViewDecodeNext, OpStringViewText, OpReferenceEndBorrow:
					allowed = true
				}
				for _, operand := range operationOperands(op) {
					if holders[operand] && !allowed && !(op.Kind == OpSliceMoveMutable && movable[operand]) {
						return fmt.Errorf("captured holder %%%d escapes through %s", operand, op.Kind)
					}
				}
				if op.Region != nil {
					if err := walk(op.Region.Blocks); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	return walk(fn.Blocks)
}

// ownerInStorage reports an owner held in address-taken storage instead of
// an SSA value: a field moves out of it, or a defer body consumes it.
// Rules: rules/control-flow/defer.md — §§ 9–10, 25; rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 139–140.
// Rules: rules/control-flow/defer.md — § 25; rules/memory/destruction.md — § 8.
func (fb *functionBuilder) ownerInStorage(binding sema.BindingID) bool {
	return fb.partialRoots[binding] || fb.deferConsumed[binding]
}

// markDeferConsumedOwners selects captured owners needing writable storage
// from Sema's validated future ownership ends in this invocation's canonical
// cleanup registrations. No nested-body syntax search or name inference is used.
// The end remains inside the executable deferred region; registration consumes
// nothing. Projected ends require storage for the root without consuming siblings.
// Rules: rules/control-flow/defer.md — §§9–11,24–25,30;
// rules/memory/destruction.md — §6.1(3), §§9–12;
// rules/compiler/semantic_ir.md — §44(2).
func (fb *functionBuilder) markDeferConsumedOwners(_ *ast.BlockStatement) {
	cleanup, ok := fb.cleanupPlan()
	if !ok {
		return
	}
	for _, registration := range cleanup.Registrations {
		plan := registration.Defer
		if plan == nil || plan.Invocation != cleanup.Invocation {
			continue
		}
		captured := map[sema.BindingID]bool{}
		for _, capture := range plan.Captures {
			captured[capture.Binding] = capture.Binding != 0
		}
		for _, end := range plan.OwnershipEnds {
			if end.Invocation != plan.Body || !captured[end.Binding] {
				continue
			}
			if fb.deferConsumed == nil {
				fb.deferConsumed = map[sema.BindingID]bool{}
			}
			fb.deferConsumed[end.Binding] = true
		}
	}
}

// readCapturedBinding reads a binding a defer body captured through its
// capture Place. A copy-trivial or trivially destructible value is read; an
// owner needing destruction is only moved out, by Sema's transfer plan: the
// move empties the writable Place and cancels the owner's pending cleanup,
// which runs after this defer, so the owner is never destroyed twice.
// Rules: rules/control-flow/defer.md — §§ 9–11, 25; rules/memory/destruction.md — §§ 8, 9.1, 9.2(3);
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 38, 55.
func (fb *functionBuilder) readCapturedBinding(identifier *ast.Identifier, fact sema.ResolvedBinding, bound binding) (builtValue, error) {
	loc := location(identifier.Token)
	if fb.owner.triviallyDestructible(fact.Type) {
		return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{bound.capture}, Location: loc}, bound.typ), nil
	}
	plan, ok := fb.owner.analyzer.ResolvedTransferPlanOf(identifier)
	if !ok || !ownedLocalMoveLowerable(plan) {
		return builtValue{}, fb.unsupported("defer body copying a captured value that needs destruction", identifier.Token)
	}
	action, tracked := fb.trackedActions[fact.ID]
	if !tracked || !bound.mutable {
		return builtValue{}, fb.unsupported("defer body consuming a captured owner without tracked writable storage", identifier.Token)
	}
	move := Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{bound.capture}, Ownership: &OwnershipFacts{}, Location: loc}
	reason := "moved"
	if plan.Site == sema.TransferSiteReturn || plan.Site == sema.TransferSiteArgument {
		reason = "transferred"
	}
	cancels := fb.ownedCancels(fact.ID, action, reason, false, loc)
	if plan.Site == sema.TransferSiteArgument {
		moved := fb.deferredResult(move, bound.typ)
		fb.pendingArgumentCancels = append(fb.pendingArgumentCancels, cancels...)
		return moved, nil
	}
	moved := fb.result(move, bound.typ)
	fb.emitAll(cancels)
	return moved, nil
}
