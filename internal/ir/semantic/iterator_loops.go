package semantic

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// LoopForIterator is a compiler-known Iterator[T] loop: repeated statically
// resolved Next calls with Some/None control flow.
// Rules: rules/control-flow/flowcontrol_for.md — § 37.
const LoopForIterator LoopKind = "for-iterator"

// buildIteratorFor lowers `for value in iterator` from Sema's
// ResolvedForIteration plan, never by rediscovering Next from member names.
// Each iteration borrows the reusable iterator storage as Sema planned, calls
// the resolved Next, directly or through the view of a ref mut Iterator[T], tests Some, binds the
// payload, by copy or by move, or discards it, and runs the body; None leaves
// the loop. It reports handled=false for loops that are not Iterator[T] loops.
//
// A fresh temporary iterator is evaluated once into loop-owned storage, which
// every way out of the loop destroys.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — § 37 "Iterator protocol", § 37.1
//   - rules/compiler/semantic_ir.md — § 65(2) loop forms, § 66(1) loop CFG
//   - rules/compiler/compiler_analysis.md — lowering consumes resolved facts
func (fb *functionBuilder) buildIteratorFor(stmt *ast.ForStatement) (bool, error) {
	plan, ok := fb.owner.analyzer.ResolvedForIterationOf(stmt)
	if !ok || plan.Kind != sema.ForIterationCompilerKnownIterator {
		return false, nil
	}
	if !fb.owner.lowersOwnership() {
		return true, fb.unsupported("Iterator[T] for loop", stmt.Token)
	}
	next, elementType, callee, err := fb.iteratorNext(plan, stmt.Token)
	if err != nil {
		return true, err
	}
	if len(stmt.Bindings) != 1 || stmt.Bindings[0].Mode != ast.ForBindingValue {
		return true, fb.unsupported("Iterator[T] for binding form", stmt.Token)
	}
	// The yielded value is the iteration's own (flowcontrol_for.md § 37): a
	// trivially copyable one is read, any other moves out of the Option.
	owned := !fb.owner.triviallyDestructible(elementType)
	action := UnionPayloadCopyTrivial
	if !fb.owner.triviallyCopyable(elementType) {
		action = UnionPayloadMove
	}
	loc := location(stmt.Token)
	optionType, err := fb.owner.internSignatureType(next.ReturnType)
	if err != nil {
		return true, err
	}
	some, _, ok := fb.optionVariants(optionType)
	if !ok {
		return true, fb.unsupported("Iterator[T] Next without an Option result", stmt.Token)
	}
	definition, _ := fb.owner.unionDefinition(optionType)
	payloadType := definition.Variants[some].Payload
	element, err := fb.owner.internType(iteratorReferent(fb.owner.concreteType(plan.SourceType)))
	if err != nil {
		return true, err
	}
	referenceType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: element, Mutable: next.ReceiverMutable})
	pass := ArgumentSharedReference
	if next.ReceiverMutable {
		pass = ArgumentMutableReference
	}
	boolType, err := fb.boolType()
	if err != nil {
		return true, err
	}

	armDepth := len(fb.armTemporaries)
	var retained *loopIterator
	if plan.Source == sema.ForIteratorFreshTemporary {
		if retained, err = fb.retainLoopIterator(stmt.Iterable, element); err != nil {
			return true, err
		}
	}

	loop := &activeLoop{id: fb.nextLoop}
	fb.nextLoop++
	record := LoopRecord{ID: loop.id, Kind: LoopForIterator, ContinuesAfter: true, Location: loc}
	fb.fn.Loops = append(fb.fn.Loops, record)
	recordIndex := len(fb.fn.Loops) - 1
	loop.condition = fb.newBlock()
	record.ConditionBlock = loop.condition.ID
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeEnter, Location: loc})

	// Condition: borrow the iterator storage, advance it through the
	// resolved Next and test Some.
	fb.current = loop.condition
	var receiver builtValue
	if retained != nil {
		receiver, err = fb.borrowLoopIterator(stmt.Iterable, *retained)
	} else {
		receiver, err = fb.buildExpr(stmt.Iterable, referenceType)
	}
	if err != nil {
		return true, err
	}
	if receiver.typ != referenceType {
		return true, fb.unsupported("Iterator[T] for loop without a resolved iterator borrow", expressionToken(stmt.Iterable))
	}
	call := Operation{Kind: OpDirectCall, Callee: callee, Operands: []ValueID{receiver.id}, ArgumentActions: []ArgumentAction{pass}, Location: loc}
	if err := fb.forwardAllocationContext(&call, next, stmt.Token); err != nil {
		return true, err
	}
	option := fb.result(call, optionType)
	isSome := fb.result(Operation{Kind: OpUnionIsVariant, Operands: []ValueID{option.id}, UnionVariant: some, Location: loc}, boolType)
	body := fb.newBlock()
	record.BodyBlock = body.ID
	exit := fb.loopExit(loop)
	leave := exit
	if owned {
		leave = fb.newBlock()
		record.ExhaustedBlock = leave.ID
	}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{isSome.id}, Successors: []BranchTarget{{Block: body.ID}, {Block: leave.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeCondition, Location: loc})
	if owned {
		// The last Next returned None: an owned Option ends explicitly on the
		// path that did not take its payload (destruction.md § 16).
		fb.current = leave
		if err := fb.destroyFreshSubject(option, fb.owner.concreteType(next.ReturnType), stmt.Token); err != nil {
			return true, err
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: exit.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeExhausted, Location: loc})
	}

	// Body: bind the yielded value, then run the source body.
	fb.current = body
	value := fb.result(Operation{Kind: OpUnionUnwrapPayload, Operands: []ValueID{option.id}, UnionVariant: some, PayloadActions: []UnionPayloadAction{action}, Location: loc}, payloadType)
	fb.loops = append(fb.loops, loop)
	err = fb.buildYieldedBody(stmt, value, elementType, owned)
	fb.loops = fb.loops[:len(fb.loops)-1]
	if err != nil {
		return true, err
	}
	if fb.current != nil {
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeBack, Location: loc})
	}
	record.ExitBlock = loop.exit.ID
	fb.current = loop.exit
	fb.fn.Loops[recordIndex] = record
	return true, fb.endArmTemporaries(armDepth)
}

// buildYieldedBody binds one yielded value and runs the loop body. An owned
// value is registered in its own scope around the body, so every way out of the
// iteration destroys it after the body's locals; a discarded one ends at once.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 11, 37
//   - rules/memory/destruction.md — §§ 6-8
func (fb *functionBuilder) buildYieldedBody(stmt *ast.ForStatement, value builtValue, element sema.Type, owned bool) error {
	source := stmt.Bindings[0]
	if source.Discard {
		if owned {
			if err := fb.destroyFreshSubject(value, element, source.Token); err != nil {
				return err
			}
		}
		return fb.buildScope(stmt.Body)
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingDeclaredAt(source.Token.File, source.Token.Line, source.Token.Column)
	if !ok {
		return fb.unsupported("unresolved for binding "+source.Name, source.Token)
	}
	fb.bindings[fact.ID] = bindingOf(value)
	registration, tracked := fb.ownedCleanupLoopBindingOf(stmt)
	if !tracked {
		if owned {
			return fb.unsupported("owned Iterator[T] yield without a resolved cleanup registration", source.Token)
		}
		return fb.buildScope(stmt.Body)
	}
	if fb.ownerInStorage(fact.ID) {
		if err := fb.declareOwnedStorageAt(source.Name, source.Token, fact.ID, registration, value, element); err != nil {
			return err
		}
	} else if err := fb.trackOwned(source.Token, registration, value, element); err != nil {
		return err
	}
	scopes := len(fb.cleanupScopes)
	fb.cleanupScopes = append(fb.cleanupScopes, registration.Scope)
	if err := fb.buildScope(stmt.Body); err != nil {
		return err
	}
	fb.runScopeCleanup(sema.CleanupExitFallthrough, source.Token)
	fb.cleanupScopes = fb.cleanupScopes[:scopes]
	return nil
}

// iteratorReferent is the iterator type itself when the source is reached
// through a reference to it.
// Rules: rules/control-flow/flowcontrol_for.md — § 37.
func iteratorReferent(typ sema.Type) sema.Type {
	if typ.Kind == sema.ReferenceType && typ.Element != nil {
		return *typ.Element
	}
	return typ
}

// iteratorNext selects the concrete Next a loop calls: Sema's resolved target,
// or, for a source whose type a specialization fixes, the target of that
// concrete type. A method of a generic implementation is demanded as a
// specialization.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 37, 37.1
//   - rules/declarations/interfaces.md — § 7.2(3)
//   - rules/compiler/monomorphization.md — §§ 8.2, 9.3
func (fb *functionBuilder) iteratorNext(plan sema.ResolvedForIteration, token lexer.Token) (sema.Function, sema.Type, FunctionID, error) {
	next, element := plan.Next, fb.owner.concreteType(plan.ElementType)
	if plan.Source == sema.ForIteratorBorrowedView {
		// The object behind the view is known only at run time.
		slot, requirement, err := fb.interfaceSlotCall(plan.SourceType, sema.InterfaceSlotMethod, next, token)
		if err != nil {
			return next, element, "", err
		}
		return requirement, element, slot.ID, nil
	}
	if len(fb.owner.substitution) != 0 {
		if resolvedElement, resolved, ok := fb.owner.analyzer.ConcreteIteratorNext(fb.owner.concreteType(plan.SourceType)); ok {
			next, element = resolved, resolvedElement
		}
	}
	if next.Token.Line == 0 {
		return next, element, "", fb.unsupported("Iterator[T] for loop without a resolved Next", token)
	}
	if isGenericInstance(next) {
		spec, err := fb.owner.demandSpecialization(&ast.CallExpression{Token: token}, next)
		if err != nil {
			return next, element, "", err
		}
		return spec.function, element, spec.id, nil
	}
	if len(next.GenericParameters) != 0 || !fb.owner.instanceMethodLowerable(next) {
		return next, element, "", fb.unsupported("Iterator[T] for loop with an unlowerable Next", token)
	}
	if err := fb.owner.declareImportedCallee(next, token); err != nil {
		return next, element, "", err
	}
	return next, element, functionID(next, fb.owner.module.Types), nil
}

// loopIterator is the loop-owned storage of a fresh iterator and the resolved
// borrow each iteration makes of it.
type loopIterator struct {
	stored ownedStorage
	borrow sema.ResolvedReferencePlan
}

// retainLoopIterator evaluates a fresh iterator once and initializes loop-owned
// storage with it. An iterator that needs destruction, and every temporary its
// expression left alive, become temporaries of the loop: they end in reverse
// order after the loop and on each return out of it.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 37, 39
//   - rules/memory/destruction.md — § 8(3), (7)
func (fb *functionBuilder) retainLoopIterator(iterable ast.Expression, element TypeID) (*loopIterator, error) {
	token := expressionToken(iterable)
	borrow, ok := fb.owner.analyzer.ResolvedReferencePlanOf(iterable)
	if !ok || !borrow.Temporary {
		return nil, fb.unsupported("fresh Iterator[T] without a resolved loop borrow", token)
	}
	pending := len(fb.temporaries)
	previous := fb.temporarySource
	fb.temporarySource = iterable
	value, err := fb.buildExpr(iterable, element)
	fb.temporarySource = previous
	if err != nil {
		return nil, err
	}
	owned := !fb.owner.triviallyDestructible(borrow.Place.Type)
	if value.typ != element || !owned && !fb.storageAllowed(element) {
		return nil, fb.unsupported("fresh Iterator[T] of this type", token)
	}
	if err := fb.retainLoopTemporaries(pending); err != nil {
		return nil, err
	}
	loc := location(token)
	id := fb.nextStorage
	fb.nextStorage++
	fb.fn.Storages = append(fb.fn.Storages, Storage{ID: id, Type: element, Mutable: true, Class: StorageLocalAutomatic, AddressTaken: true, Location: loc})
	fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: loc})
	stored := ownedStorage{storage: id, place: borrow.Place, typ: element, scope: fb.currentCleanupScope()}
	if !owned {
		fb.emit(Operation{Kind: OpStorageInit, Storage: id, Operands: []ValueID{value.id}, Location: loc})
		return &loopIterator{stored: stored, borrow: borrow}, nil
	}
	root := fb.ownedStoragePlace(stored, token)
	fb.emit(Operation{Kind: OpOwnInitializePlace, Operands: []ValueID{root.id, value.id}, Ownership: &OwnershipFacts{}, Location: loc})
	fb.armTemporaries = append(fb.armTemporaries, pendingTemporary{typ: borrow.Place.Type, token: token, loops: len(fb.loops), scopes: len(fb.cleanupScopes), stored: &stored})
	return &loopIterator{stored: stored, borrow: borrow}, nil
}

// retainLoopTemporaries hands the temporaries a loop source left alive above
// depth to the loop, which ends them after its exit and on each return out.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 37, 39;
// rules/memory/destruction.md — § 8(3), (7).
func (fb *functionBuilder) retainLoopTemporaries(depth int) error {
	for _, temporary := range fb.temporaries[depth:] {
		if !fb.dominatesCurrent(temporary.block) {
			return fb.unsupported("owned temporary created on only some paths of its full expression (P17-40)", temporary.token)
		}
		temporary.scopes = len(fb.cleanupScopes)
		fb.armTemporaries = append(fb.armTemporaries, temporary)
	}
	fb.temporaries = fb.temporaries[:depth]
	return nil
}

// borrowLoopIterator borrows the loop-owned iterator for one Next call.
// Rules: rules/control-flow/flowcontrol_for.md — § 37.
func (fb *functionBuilder) borrowLoopIterator(iterable ast.Expression, iterator loopIterator) (builtValue, error) {
	token := expressionToken(iterable)
	reference := &ast.RefExpression{Token: token, Mutable: iterator.borrow.Facts.MutableAuthority, Value: iterable}
	return fb.emitBorrow(reference, iterator.borrow, fb.ownedStoragePlace(iterator.stored, token))
}

func bindingOf(value builtValue) binding { return binding{value: value.id, typ: value.typ} }
