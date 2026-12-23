package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildTestingRun lowers testing.Run(name, body) synchronously: the body is
// built as its own internal subtest function (a nested invocation with its
// own failure state, outcome and cleanup), copy captures become its
// parameters, and the parent brackets the call with subtest events, marks
// itself failed when the child failed (a skipped child does not) and
// yields the child outcome as the testing.TestResult value. The outcome
// encoding equals the TestResult ordinals (Passed 0, Failed 1, Skipped 2).
//
// Rules:
//   - rules/tooling/testing.md — §§ 21, 22.2–22.8, 22.11, 33.1–33.2, 36.1
func (fb *functionBuilder) buildTestingRun(call *ast.CallExpression, operation sema.ResolvedTestingOperation) (builtValue, error) {
	token := testingOperationToken(call)
	if fb.test == nil {
		return builtValue{}, fb.unsupported("testing.Run outside a test entry", token)
	}
	if fb.inDeferBody {
		return builtValue{}, fb.unsupported("testing operation inside a test defer body", token)
	}
	// A literal name is host metadata; any other name, and an empty one,
	// travels with the started event, where the host rejects an empty name
	// (testing.md §§ 22.3, 22.10).
	staticName := ""
	var name []ValueID
	if literal, ok := operation.Name.(*ast.StringLiteral); ok && literal.Value != "" {
		staticName = literal.Value
	} else if ok {
		stringType := fb.owner.module.Types.Intern(Type{Kind: TypeString, Name: "string"})
		name = []ValueID{fb.result(Operation{Kind: OpConstString, Location: location(token)}, stringType).id}
	} else {
		var err error
		if name, err = fb.testingMessage(operation.Name, token); err != nil {
			return builtValue{}, err
		}
	}
	lambda := operation.Body
	records, _ := fb.owner.analyzer.ResolvedLambdaCapturesOf(lambda)
	if len(records) != len(lambda.Captures) {
		return builtValue{}, fb.unsupported("subtest body with unresolved captures", lambda.Token)
	}
	loc := location(token)
	var captures []subtestParameter
	for index, capture := range lambda.Captures {
		record := records[index]
		move := record.Transfer == sema.CaptureTransferMove
		if capture.Name == nil || !move && record.Transfer != sema.CaptureTransferCopy && record.Transfer != sema.CaptureTransferBorrow {
			return builtValue{}, fb.unsupported("subtest capture without a resolved transfer", capture.Token)
		}
		fact, ok := fb.owner.analyzer.ResolvedBindingOf(capture.Name)
		if !ok {
			return builtValue{}, fb.unsupported("subtest capture without a resolved binding", capture.Name.Token)
		}
		bind, ok := fb.bindings[fact.ID]
		if !ok || bind.capture != 0 || bind.referent != 0 {
			return builtValue{}, fb.unsupported("subtest capture of a captured or reference binding", capture.Name.Token)
		}
		if record.Transfer == sema.CaptureTransferBorrow {
			parameter, err := fb.subtestBorrowCapture(capture.Name, fact.ID, bind)
			if err != nil {
				return builtValue{}, err
			}
			captures = append(captures, parameter)
			continue
		}
		value, action, err := fb.subtestCaptureValue(capture.Name, fact.ID, bind, move, record)
		if err != nil {
			return builtValue{}, err
		}
		captures = append(captures, subtestParameter{binding: fact.ID, name: capture.Name.Value, value: value, action: action, typ: record.CapturedType, token: capture.Name.Token})
	}
	if err := fb.endFullExpression(); err != nil {
		return builtValue{}, err
	}

	entry := fb.test.entry
	site := uint32(len(entry.Subtests) + 1)
	entry.Subtests = append(entry.Subtests, TestSubtest{ID: site, Parent: fb.test.site, Name: staticName, RuntimeName: len(name) != 0, Location: loc})
	child, err := fb.owner.buildSubtestFunction(fb, lambda, site, captures)
	if err != nil {
		return builtValue{}, err
	}

	fb.emit(Operation{Kind: OpTestEvent, Operands: name, TestEvent: &TestEventFacts{Kind: TestEventSubtestStarted, Subtest: site, Text: len(name) != 0}, Location: loc})
	arguments := make([]ValueID, len(captures))
	actions := make([]ArgumentAction, len(captures))
	for index, capture := range captures {
		arguments[index] = capture.value.id
		actions[index] = capture.action
	}
	// An invocation whose defers record failures reports into a state its
	// parent owns; its outcome is known once its cleanup has run (§ 21.5(11)).
	state := StorageID(0)
	if child.Subtest.Received {
		var reference builtValue
		state, reference = fb.declareTestState(fb.test.boolType, loc)
		arguments = append(arguments, reference.id)
		actions = append(actions, ArgumentMutableReference)
	}
	outcome := fb.result(Operation{Kind: OpDirectCall, Callee: child.ID, Operands: arguments, ArgumentActions: actions, Location: loc}, fb.test.outcomeType)
	if state != 0 {
		outcome = fb.completedOutcome(state, outcome, fb.test.boolType, loc)
	}
	fb.emit(Operation{Kind: OpTestEvent, Operands: []ValueID{outcome.id}, TestEvent: &TestEventFacts{Kind: TestEventSubtestFinished, Subtest: site}, Location: loc})
	// § 22.7: a failed child marks the parent failed; § 22.8: a skipped child does not.
	failedOutcome := fb.testOutcomeConstant(TestOutcomeFailed, loc)
	childFailed := fb.result(Operation{Kind: OpIntCompare, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{outcome.id, failedOutcome.id}, Location: loc}, fb.test.boolType)
	mark := fb.newBlock()
	join := fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{childFailed.id}, Successors: []BranchTarget{{Block: mark.ID}, {Block: join.ID}}, Location: loc})
	fb.current = mark
	fb.recordTestFailure(loc)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID}}, Location: loc})
	fb.current = join
	result, err := fb.testResultValue(outcome, loc)
	if err != nil {
		return builtValue{}, err
	}
	return result, nil
}

type subtestParameter struct {
	binding sema.BindingID
	name    string
	value   builtValue
	action  ArgumentAction
	typ     sema.Type
	token   lexer.Token
	// reference is the callee-side facts of a borrow capture, which the
	// subtest receives as a reference parameter.
	reference *ReferenceMetadata
}

// subtestBorrowCapture borrows the parent binding's Place at a ref or ref mut
// capture with Sema's reference plan and passes the reference to the subtest
// function, which receives it as a caller-owned reference parameter.
// Rules: rules/declarations/lambda-functions.md — §§ 19–20, 23;
// rules/tooling/testing.md — § 22.4; rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 59–60.
func (fb *functionBuilder) subtestBorrowCapture(name *ast.Identifier, id sema.BindingID, bind binding) (subtestParameter, error) {
	if fb.owner.maxPackage < referenceLoweringPackage {
		return subtestParameter{}, fb.unsupported("subtest borrow capture (reference package)", name.Token)
	}
	plan, ok := fb.owner.analyzer.ResolvedReferencePlanOf(name)
	callee, calleeOK := fb.owner.analyzer.ResolvedSubtestBorrowCaptureFactsOf(name)
	if !ok || !calleeOK || !plan.Facts.Checkable() || !callee.Checkable() {
		return subtestParameter{}, fb.unsupported("subtest borrow capture without checkable reference facts", name.Token)
	}
	if plan.Reborrow || bind.capture != 0 || bind.referent != 0 {
		return subtestParameter{}, fb.unsupported("subtest borrow capture of a reference holder", name.Token)
	}
	mutable := plan.Facts.MutableAuthority
	loc := location(name.Token)
	var place builtValue
	if owned, isOwned := fb.ownedStorages[id]; isOwned {
		place = fb.ownedStoragePlace(owned, name.Token)
	} else if bind.storage != 0 {
		fb.markStorageAddressTaken(bind.storage)
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: bind.typ, Mutable: bind.mutable})
		place = fb.placeResult(Operation{Kind: OpPlaceStorageRoot, Storage: bind.storage, Place: placeMetadataOf(plan.Place), Location: loc}, placeType)
	} else {
		if mutable {
			return subtestParameter{}, fb.unsupported("mutable borrow capture of an immutable binding", name.Token)
		}
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: bind.typ})
		place = fb.placeResult(Operation{Kind: OpPlaceValueRoot, Operands: []ValueID{bind.value}, Place: placeMetadataOf(plan.Place), Location: loc}, placeType)
	}
	kind, ownership, action := OpReferenceBorrowShared, OwnershipSharedReference, ArgumentSharedReference
	if mutable {
		kind, ownership, action = OpReferenceBorrowMutable, OwnershipMutableReference, ArgumentMutableReference
	}
	element := bind.typ
	referenceType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: element, Mutable: mutable})
	value := fb.newValue(referenceType, ownership, loc)
	metadata := referenceMetadataOf(plan.Facts)
	fb.emit(Operation{Kind: kind, Operands: []ValueID{place.id}, Results: []Value{value}, Reference: metadata, Location: loc})
	fb.recordReference(value.ID, metadata)
	return subtestParameter{binding: id, name: name.Value, value: builtValue{id: value.ID, typ: referenceType}, action: action, token: name.Token, reference: referenceMetadataOf(callee)}, nil
}

// subtestCaptureValue reads a copy capture or performs a move capture of the
// parent binding: a copy reads the trivially destructible value; a move
// transfers the whole owned local into the subtest's environment, cancelling
// the parent's registration, so only the subtest destroys it.
// Rules: rules/declarations/lambda-functions.md — §§ 16–17, 23;
// rules/tooling/testing.md — § 22.4; rules/memory/destruction.md — § 9.2.
func (fb *functionBuilder) subtestCaptureValue(name *ast.Identifier, id sema.BindingID, bind binding, move bool, record sema.CaptureRecord) (builtValue, ArgumentAction, error) {
	trivial := fb.owner.triviallyDestructible(record.CapturedType)
	if owned, isOwned := fb.ownedStorages[id]; isOwned {
		if !move {
			return builtValue{}, "", fb.unsupported("subtest copy capture of a value with cleanup", name.Token)
		}
		value, err := fb.readOwnedStorage(name, id, owned)
		return value, ArgumentMove, err
	}
	value := builtValue{id: bind.value, typ: bind.typ}
	if bind.storage != 0 {
		value = fb.result(Operation{Kind: OpStorageLoad, Storage: bind.storage, Location: location(name.Token)}, bind.typ)
	}
	if !move || trivial && fb.trackedActions[id] == 0 {
		if !trivial {
			return builtValue{}, "", fb.unsupported("subtest copy capture of a value with cleanup", name.Token)
		}
		return value, ArgumentCopyTrivial, nil
	}
	moved, handled, err := fb.moveOwnedLocal(name, id, value)
	if err != nil {
		return builtValue{}, "", err
	}
	if !handled {
		return builtValue{}, "", fb.unsupported("subtest move capture without a resolved transfer", name.Token)
	}
	return moved, ArgumentMove, nil
}

// testResultValue selects the testing.TestResult case of a uint8 outcome by
// identity (Failed, Skipped, otherwise Passed).
// Rules: rules/tooling/testing.md — § 22.6 "Result".
func (fb *functionBuilder) testResultValue(outcome builtValue, loc Location) (builtValue, error) {
	resultType, err := fb.owner.internType(sema.TestResultType())
	if err != nil {
		return builtValue{}, err
	}
	definition, ok := fb.owner.enumDefinition(resultType)
	if !ok {
		return builtValue{}, fmt.Errorf("testing.TestResult has no enum definition")
	}
	// The outcome code selects the case by identity (Failed, Skipped,
	// otherwise Passed); no integer-to-enum conversion is involved.
	constant := func(name string) (builtValue, error) {
		caseID, ok := enumCaseIDByName(definition, name)
		if !ok {
			return builtValue{}, fmt.Errorf("testing.TestResult has no case %s", name)
		}
		return fb.result(Operation{Kind: OpEnumConstant, EnumCase: caseID, Location: loc}, resultType), nil
	}
	exit := fb.newBlock()
	parameter := fb.newValue(resultType, OwnershipImmediate, loc)
	exit.Parameters = []Value{parameter}
	for _, outcomeCase := range []struct {
		code uint8
		name string
	}{{TestOutcomeFailed, "Failed"}, {TestOutcomeSkipped, "Skipped"}} {
		code := fb.testOutcomeConstant(outcomeCase.code, loc)
		matches := fb.result(Operation{Kind: OpIntCompare, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{outcome.id, code.id}, Location: loc}, fb.test.boolType)
		value, err := constant(outcomeCase.name)
		if err != nil {
			return builtValue{}, err
		}
		next := fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{matches.id}, Successors: []BranchTarget{
			{Block: exit.ID, Arguments: []ValueID{value.id}}, {Block: next.ID},
		}, Location: loc})
		fb.current = next
	}
	passed, err := constant("Passed")
	if err != nil {
		return builtValue{}, err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: exit.ID, Arguments: []ValueID{passed.id}}}, Location: loc})
	fb.current = exit
	return builtValue{id: parameter.ID, typ: resultType}, nil
}

// buildSubtestFunction builds a testing.Run body as an internal parameterless
// (apart from copy captures) function returning its uint8 outcome, with the
// Sema cleanup plan of the subtest invocation: its terminations, bare
// returns and propagated errors end the subtest after its own cleanup.
// Rules: rules/tooling/testing.md — §§ 9.3–9.5, 21, 22.4–22.5, 22.11.
func (b *builder) buildSubtestFunction(parent *functionBuilder, lambda *ast.LambdaExpression, site uint32, captures []subtestParameter) (*Function, error) {
	root := parent.test.entry
	loc := location(lambda.Token)
	name := fmt.Sprintf("test#%d.subtest#%d", root.ID, site)
	fn := &Function{ID: FunctionID(b.module.Identity + "::" + name + "()"), Name: name, ReturnType: parent.test.outcomeType, Location: loc}
	b.module.Functions = append(b.module.Functions, fn)
	outcomeSema := sema.Type{Name: "uint8", Kind: sema.UintType}
	resolved := sema.Function{Name: name, Module: b.module.Identity, ReturnType: outcomeSema}
	fb := &functionBuilder{owner: b, fn: fn, bindings: map[sema.BindingID]binding{}, nextStorage: 1, nextMatch: 1, nextLoop: 1, resolved: &resolved}
	plan, ok := b.analyzer.ResolvedSubtestCleanupPlanOf(lambda)
	if !ok {
		return nil, fb.unsupported("subtest body without a cleanup plan", lambda.Token)
	}
	fb.invocationPlan = &plan
	var pending []pendingCapture
	for _, capture := range captures {
		ownership := OwnershipImmediate
		switch capture.action {
		case ArgumentMove:
			ownership = OwnershipOwned
		case ArgumentSharedReference:
			ownership = OwnershipSharedReference
		case ArgumentMutableReference:
			ownership = OwnershipMutableReference
		}
		value := fb.newValue(capture.value.typ, ownership, location(capture.token))
		fn.Parameters = append(fn.Parameters, Parameter{Name: capture.name, Value: value, Location: location(capture.token), Reference: capture.reference})
		if capture.reference != nil {
			// § 19: the borrow holder is not rebindable; the body reaches
			// the referent through *name.
			fb.recordReference(value.ID, capture.reference)
			fb.bindings[capture.binding] = binding{value: value.ID, typ: capture.value.typ}
			continue
		}
		pending = append(pending, pendingCapture{binding: capture.binding, name: capture.name, value: value.ID, typ: capture.value.typ, sourceType: capture.typ, token: capture.token})
	}
	decl := &ast.FunctionDeclaration{Token: lambda.Token, Name: &ast.Identifier{Token: lambda.Token, Value: name}, Body: lambda.Body}
	block := fb.newBlock()
	fn.Entry = block.ID
	fb.current = block
	// § 18: an owned capture is a mutable field of the subtest's environment;
	// one that needs destruction is owned by the subtest invocation, which
	// destroys it at its exits unless the body moved it out.
	registrations := map[sema.BindingID]sema.ResolvedOwnedCleanupRegistration{}
	for _, registration := range b.analyzer.ResolvedSubtestOwnedCapturesOf(lambda) {
		registrations[registration.Binding] = registration
	}
	for _, capture := range pending {
		if registration, owned := registrations[capture.binding]; owned {
			if err := fb.declareOwnedStorageAt(capture.name, capture.token, capture.binding, registration, builtValue{id: capture.value, typ: capture.typ}, capture.sourceType); err != nil {
				return nil, err
			}
			continue
		}
		if !b.triviallyDestructible(capture.sourceType) {
			return nil, fb.unsupported("subtest capture of a value with cleanup without an owned registration", capture.token)
		}
		id := fb.nextStorage
		fb.nextStorage++
		fn.Storages = append(fn.Storages, Storage{ID: id, Name: capture.name, Type: capture.typ, Mutable: true, Class: StorageLocalAutomatic, Location: location(capture.token)})
		fb.bindings[capture.binding] = binding{storage: id, typ: capture.typ, mutable: true}
		fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: location(capture.token)})
		fb.emit(Operation{Kind: OpStorageInit, Storage: id, Operands: []ValueID{capture.value}, Location: location(capture.token)})
	}
	fn.Subtest = &SubtestEntry{Test: root.ID, Site: site}
	fb.test = &testInvocation{entry: root, boolType: parent.test.boolType, outcomeType: parent.test.outcomeType, site: site}
	if b.defersTestingOperations(lambda.Body) {
		fb.test.received = fb.receiveTestState(parent.test.boolType, loc)
		fn.Subtest.Received, fn.Subtest.FailureReference = true, *fb.test.received
	} else {
		fb.test.failed = fb.declareInvocationFailure("$subtest.failed", parent.test.boolType, loc)
		fn.Subtest.FailureStorage = fb.test.failed
	}

	fb.markPathDependentBindings(lambda.Body)
	fb.markPartialRoots(lambda.Body)
	fb.markDeferReadOwners(lambda.Body)
	fb.markDeferConsumedOwners(lambda.Body)
	if err := fb.buildStatements(lambda.Body.Statements); err != nil {
		return nil, err
	}
	if fb.current != nil {
		if err := fb.finishTest(TestOutcomePassed, lambda.Token); err != nil {
			return nil, err
		}
	}
	if err := fb.normalizeSliceBorrowEnds(); err != nil {
		return nil, err
	}
	if err := fb.runFunctionCleanup(decl); err != nil {
		return nil, err
	}
	return fn, nil
}

// pendingCapture is one copy capture of a subtest body: the captured
// binding, now read through the subtest's parameter.
type pendingCapture struct {
	binding    sema.BindingID
	name       string
	value      ValueID
	typ        TypeID
	sourceType sema.Type
	token      lexer.Token
}
