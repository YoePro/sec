package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// Test outcome encoding of a test entry's uint8 result (testing.md § 3.3).
// The generated harness and the host decode outcomes by these values, never
// by symbol spelling (testing.md § 33.3).
const (
	TestOutcomePassed  uint8 = 0
	TestOutcomeFailed  uint8 = 1
	TestOutcomeSkipped uint8 = 2
)

// OpTestEvent reports one logical test event of the current invocation
// (testing.md §§ 15, 16, 17, 35.4): it has no operands or results and names
// its compact AssertionId in the enclosing TestEntry.
const OpTestEvent OpKind = "test.event"

// TestEventKind is the logical event a test.event reports.
type TestEventKind string

const (
	TestEventExpectFailed  TestEventKind = "expect-failed"
	TestEventRequireFailed TestEventKind = "require-failed"
	TestEventFail          TestEventKind = "fail"
	TestEventSkip          TestEventKind = "skip"
	TestEventLog           TestEventKind = "log"
	// TestEventUnexpectedError reports an Err that propagated to the test
	// boundary; its single operand is the error value, so the event keeps
	// the concrete error identity (testing.md §§ 10.2-10.3).
	TestEventUnexpectedError TestEventKind = "unexpected-error"
	// TestEventSubtestStarted and TestEventSubtestFinished bracket one
	// testing.Run invocation in its parent; they name the subtest site, and
	// the finished event carries the child's uint8 outcome (testing.md
	// §§ 22.4-22.5, 36.1).
	TestEventSubtestStarted  TestEventKind = "subtest-started"
	TestEventSubtestFinished TestEventKind = "subtest-finished"
)

// TestEventFacts identify the event of a test.event operation.
type TestEventFacts struct {
	Kind TestEventKind
	// Assertion is the compact AssertionId: an index+1 into the enclosing
	// TestEntry.Assertions.
	Assertion uint32
	// Subtest is the compact subtest site id of a subtest event: an
	// index+1 into the root TestEntry.Subtests.
	Subtest uint32
	// Text marks the last operand as a runtime string: the message of an
	// assertion event or the name of a started subtest (§§ 12-18, 22.3).
	Text bool
}

// TestSubtest is the host-side metadata of one testing.Run site of a test:
// its compact site id, the enclosing site (0 for the test body), the
// literal name and its source location (testing.md §§ 6, 22.2-22.3).
type TestSubtest struct {
	ID       uint32
	Parent   uint32
	Name     string
	Location Location
	// RuntimeName: the started event carries the name (testing.md § 22.3).
	RuntimeName bool
}

// SubtestEntry is the explicit metadata of an invocation body function: the
// root TestId, its subtest site and its monotonic failure state. Its events
// use the root test's assertion and subtest tables. An invocation whose defers
// record failures receives the state from its caller (Received) as
// FailureReference, its last parameter, and has no storage of its own; only such a body may be the
// test's own body, at site 0.
type SubtestEntry struct {
	Test             uint32
	Site             uint32
	FailureStorage   StorageID
	Received         bool
	FailureReference ValueID
}

// TestEntry is the explicit test metadata of a test body built as a Semantic
// IR function (testing.md § 33.1): identity, name and source location, the
// compact TestId, and the invocation-local monotonic failure state.
type TestEntry struct {
	// ID is the compact TestId: the 1-based position of the test among the
	// module's valid tests in source order, after the TestIDBase of the
	// earlier modules of a multi-module plan.
	ID       uint32
	Module   string
	Path     []string
	Name     string
	Category string
	Source   Location
	// FailureStorage is the invocation-local bool storage recording that a
	// failure happened; it only ever changes from false to true (§ 9.5).
	FailureStorage StorageID
	// Assertions are the host-side metadata of the invocation's events, by
	// compact AssertionId (ID = index+1). A literal message stays here; only
	// a runtime message travels with its event (testing.md § 35.4).
	Assertions []TestAssertion
	// Subtests are the testing.Run sites of the test and its subtests, by
	// compact site id (ID = index+1).
	Subtests []TestSubtest
}

// TestAssertion is the source metadata of one test event site.
type TestAssertion struct {
	ID         uint32
	Kind       TestEventKind
	Location   Location
	Message    string
	HasMessage bool
	// RuntimeMessage: the event carries the message evaluated at run time.
	RuntimeMessage bool
	// ErrorType names the static error type of an unexpected-error event;
	// ErrorTypeID is that type in the module's type table, so the host can
	// render the reported error identity (testing.md § 31.3).
	ErrorType   string
	ErrorTypeID TypeID
	// ErrorVariants names the variants of a union error type in declaration
	// order; the event of such a site carries the variant index as its
	// identity instead of the payload-carrying value (§§ 10.2-10.3).
	ErrorVariants []string
	// ErrorPayloads is the transport format of the scalar payload of each
	// variant (by index) whose event also carries that payload (§ 10.3).
	ErrorPayloads map[uint32]TestValueFormat
	// Equality marks the failure of ExpectEqual/RequireEqual: the values
	// were not equal; ComparedType names their type (testing.md § 19.4).
	Equality     bool
	ComparedType string
	// Values is the format of the expected and actual values the failure
	// event carries as its two operands; nil when the compared type has no
	// transported representation (§ 19.4 fallback).
	Values *TestValueFormat
}

// testInvocation is the state of the test or subtest invocation being
// built; entry is always the root test's metadata.
type testInvocation struct {
	entry       *TestEntry
	failed      StorageID
	boolType    TypeID
	outcomeType TypeID
	// site is the subtest site of a subtest body, 0 for the test body.
	site uint32
	// received is the caller-owned failure state of an invocation that
	// decides its outcome after cleanup, and captured its Place inside the
	// defer body being built; both are nil for a state in failed.
	received, captured *ValueID
}

// buildTestEntries builds each valid, selected test body of the requested
// module as a test entry, in source order; the TestId is the position among
// all valid tests. Only a test compilation reaches here.
// Rules: rules/tooling/testing.md — §§ 9, 21, 26, 33.1–33.3.
func (b *builder) buildTestEntries(program *ast.Program, selected func(sema.TestIdentity) bool, base uint32) error {
	if b.analyzer.CompilationMode() != sema.CompilationTest {
		return fmt.Errorf("test entries require a TestCompilationPlan analysis")
	}
	current := ""
	ordinal := base
	for _, statement := range program.Statements {
		if declaration, ok := statement.(*ast.ModuleStatement); ok {
			current = declaration.Path
			continue
		}
		test, ok := statement.(*ast.TestDeclaration)
		if !ok || current != b.module.Identity || test == nil || test.Body == nil {
			continue
		}
		metadata, valid := b.analyzer.ResolvedTestMetadataOf(test)
		if !valid {
			continue
		}
		ordinal++
		if selected != nil && !selected(metadata.Identity) {
			continue
		}
		if err := b.buildTestEntry(test, metadata, ordinal); err != nil {
			return err
		}
	}
	return nil
}

// buildTestEntry lowers one test body to a parameterless function returning
// its uint8 outcome. Normal completion and bare return produce Passed unless
// a failure was recorded; every controlled exit runs ordinary cleanup.
// Rules: rules/tooling/testing.md — §§ 9.2–9.5, 21, 33.1–33.2.
func (b *builder) buildTestEntry(test *ast.TestDeclaration, metadata sema.ResolvedTestMetadata, ordinal uint32) error {
	boolType, err := b.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return err
	}
	outcomeSema := sema.Type{Name: "uint8", Kind: sema.UintType}
	outcomeType, err := b.internType(outcomeSema)
	if err != nil {
		return err
	}
	loc := location(test.Token)
	entry := &TestEntry{
		ID: ordinal, Module: metadata.Identity.Module, Path: append([]string(nil), metadata.Identity.Path...),
		Name: metadata.Name, Category: string(metadata.Category),
		Source: Location{File: metadata.Source.File, Line: metadata.Source.Line, Column: metadata.Source.Column},
	}
	name := fmt.Sprintf("test#%d", ordinal)
	fn := &Function{ID: FunctionID(b.module.Identity + "::" + name + "()"), Name: name, ReturnType: outcomeType, Location: loc, Test: entry}
	deferred := b.defersTestingOperations(test.Body)
	if deferred {
		root := &functionBuilder{owner: b, fn: fn, bindings: map[sema.BindingID]binding{}, nextStorage: 1, nextMatch: 1, nextLoop: 1}
		b.module.Functions = append(b.module.Functions, fn)
		name += ".body"
		fn = &Function{ID: FunctionID(b.module.Identity + "::" + name + "()"), Name: name, ReturnType: outcomeType, Location: loc}
		root.buildDeferredTestEntry(entry, fn, boolType, outcomeType, loc)
	}
	if b.maxPackage >= arenaLoweringPackage {
		fn.ArenaDemand = arenaDemandFactsOf(b.analyzer.ArenaDemandSummariesOf(test.Body))
	}
	b.module.Functions = append(b.module.Functions, fn)
	requester := b.building
	b.building = fn.ID
	defer func() { b.building = requester }()
	resolved := sema.Function{Name: name, Module: b.module.Identity, ReturnType: outcomeSema}
	fb := &functionBuilder{owner: b, fn: fn, bindings: map[sema.BindingID]binding{}, nextStorage: 1, nextMatch: 1, nextLoop: 1, resolved: &resolved, body: test.Body}
	if plan, ok := b.analyzer.ResolvedTestCleanupPlanOf(test); ok {
		fb.invocationPlan = &plan
	}
	// The synthetic declaration only anchors the invocation's implicit
	// fallthrough exit and entry-root facts at the test keyword; it is never
	// a source-callable function (testing.md § 5.7).
	decl := &ast.FunctionDeclaration{Token: test.Token, Name: &ast.Identifier{Token: test.Token, Value: name}, Body: test.Body}
	block := fb.newBlock()
	fn.Entry = block.ID
	fb.current = block
	if b.lowersAllocationContexts() && b.analyzer.RequiresAllocationContextAt(test.Token) {
		capabilities := b.analyzer.AllocationCapabilities()
		if !capabilities.HasActiveArenaContext() {
			return fb.unsupported("test entry requiring an allocation context without a target-provided context (profile "+capabilities.Profile+")", test.Token)
		}
		fb.produceTargetAllocationContext(capabilities.Profile, location(decl.Name.Token))
	}
	fb.test = &testInvocation{entry: entry, boolType: boolType, outcomeType: outcomeType}
	if deferred {
		fb.test.received = fb.receiveTestState(boolType, loc)
		fn.Subtest = &SubtestEntry{Test: entry.ID, Received: true, FailureReference: *fb.test.received}
	} else {
		fb.test.failed = fb.declareInvocationFailure("$test.failed", boolType, loc)
		entry.FailureStorage = fb.test.failed
	}

	fb.markPathDependentBindings(test.Body)
	fb.markPartialRoots(test.Body)
	fb.markDeferReadOwners(test.Body)
	fb.markDeferConsumedOwners(test.Body)
	if err := fb.buildStatements(test.Body.Statements); err != nil {
		return err
	}
	if fb.current != nil {
		if err := fb.finishTest(TestOutcomePassed, test.Token); err != nil {
			return err
		}
	}
	if err := fb.normalizeSliceBorrowEnds(); err != nil {
		return err
	}
	return fb.runFunctionCleanup(decl)
}

// declareInvocationFailure declares the invocation's own failure state, unset.
// Rules: rules/tooling/testing.md — § 9.5 "Failure state is monotonic".
func (fb *functionBuilder) declareInvocationFailure(name string, boolType TypeID, loc Location) StorageID {
	id := fb.nextStorage
	fb.nextStorage++
	fb.fn.Storages = append(fb.fn.Storages, Storage{ID: id, Name: name, Type: boolType, Mutable: true, Class: StorageLocalAutomatic, Location: loc})
	unset := false
	value := fb.result(Operation{Kind: OpConstBool, Bool: &unset, Location: loc}, boolType)
	fb.emit(Operation{Kind: OpStorageDeclare, Storage: id, Location: loc})
	fb.emit(Operation{Kind: OpStorageInit, Storage: id, Operands: []ValueID{value.id}, Location: loc})
	return id
}

// buildTestingOperation lowers a resolved compiler-known testing statement.
// Rules: rules/tooling/testing.md — §§ 12–17, 21.
func (fb *functionBuilder) buildTestingOperation(call *ast.CallExpression, operation sema.ResolvedTestingOperation) error {
	token := testingOperationToken(call)
	if fb.test == nil {
		return fb.unsupported("testing operation outside a test entry", token)
	}
	if fb.inDeferBody {
		if err := fb.requireDeferredTestingOperation(operation.Kind, token); err != nil {
			return err
		}
	}
	loc := location(token)
	switch operation.Kind {
	case sema.TestingOperationLog:
		id := fb.testAssertion(TestEventLog, token, operation.Message)
		message, err := fb.testingMessage(operation.Message, token)
		if err != nil {
			return err
		}
		fb.emitTestEvent(TestEventLog, id, message, loc)
		return nil
	case sema.TestingOperationPass:
		return fb.finishTest(TestOutcomePassed, token)
	case sema.TestingOperationFail:
		id := fb.testAssertion(TestEventFail, token, operation.Message)
		message, err := fb.testingMessage(operation.Message, token)
		if err != nil {
			return err
		}
		fb.emitTestEvent(TestEventFail, id, message, loc)
		fb.recordTestFailure(loc)
		return fb.finishTest(TestOutcomeFailed, token)
	case sema.TestingOperationSkip:
		id := fb.testAssertion(TestEventSkip, token, operation.Message)
		message, err := fb.testingMessage(operation.Message, token)
		if err != nil {
			return err
		}
		// A skip after a recorded failure keeps Failed; the event retains
		// the skip request for tooling (§ 9.6).
		fb.emitTestEvent(TestEventSkip, id, message, loc)
		return fb.finishTest(TestOutcomeSkipped, token)
	case sema.TestingOperationExpect, sema.TestingOperationRequire:
		return fb.buildTestingCheck(operation, operation.Condition, "", token)
	case sema.TestingOperationExpectEqual, sema.TestingOperationRequireEqual:
		if operation.Equality == nil || operation.Equality.Comparison == nil {
			return fb.unsupported("testing."+string(operation.Kind)+" without a resolved equality plan", token)
		}
		return fb.buildTestingCheck(operation, operation.Equality.Comparison, sema.TypeDisplayName(operation.Equality.OperandType), token)
	case sema.TestingOperationRun:
		_, err := fb.buildTestingRun(call, operation)
		return err
	default:
		return fb.unsupported("testing."+string(operation.Kind), token)
	}
}

// buildTestingCheck lowers Expect and ExpectEqual (record and continue) and
// Require and RequireEqual (record and end the invocation as Failed through
// ordinary cleanup). An equality expectation checks Sema's `expected ==
// actual` comparison, which evaluates each operand exactly once with
// canonical Sec equality; its failure metadata names the compared type
// (comparedType) because the event carries no operand values.
// Rules: rules/tooling/testing.md — §§ 16.1, 17.1, 18.2-18.6, 19.4, 21.1.
func (fb *functionBuilder) buildTestingCheck(operation sema.ResolvedTestingOperation, check ast.Expression, comparedType string, token lexer.Token) error {
	kind := TestEventExpectFailed
	if operation.Kind == sema.TestingOperationRequire || operation.Kind == sema.TestingOperationRequireEqual {
		kind = TestEventRequireFailed
	}
	id := fb.testAssertion(kind, token, operation.Message)
	var capture *equalityCapture
	if operation.Equality != nil {
		fb.test.entry.Assertions[id-1].Equality = true
		fb.test.entry.Assertions[id-1].ComparedType = comparedType
		capture = &equalityCapture{comparison: check}
	}
	enclosing := fb.equality
	fb.equality = capture
	condition, err := fb.buildCondition(check)
	fb.equality = enclosing
	if err != nil {
		return err
	}
	// The message is an ordinary argument: evaluated once, after the
	// condition, whether or not the check fails (operators.md evaluation order).
	message, err := fb.testingMessage(operation.Message, token)
	if err != nil {
		return err
	}
	if err := fb.endFullExpression(); err != nil {
		return err
	}
	loc := location(token)
	failure := fb.newBlock()
	success := fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, Location: loc})
	fb.current = failure
	var values []ValueID
	if capture != nil && len(capture.values) == 2 && capture.values[0].typ == capture.values[1].typ {
		if format, ok := testValueFormat(fb.owner.module, capture.values[0].typ); ok {
			fb.test.entry.Assertions[id-1].Values = &format
			values = []ValueID{capture.values[0].id, capture.values[1].id}
		}
	}
	values = append(values, message...)
	fb.emit(Operation{Kind: OpTestEvent, Operands: values, TestEvent: &TestEventFacts{Kind: kind, Assertion: id, Text: len(message) != 0}, Location: loc})
	fb.recordTestFailure(loc)
	if kind == TestEventExpectFailed {
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: success.ID}}, Location: loc})
	} else {
		cleaned := fb.scopesCleaned
		if err := fb.finishTest(TestOutcomeFailed, token); err != nil {
			return err
		}
		fb.scopesCleaned = cleaned
	}
	fb.current = success
	return nil
}

// finishTest ends the current invocation with the requested outcome after
// ordinary cleanup; an earlier recorded failure keeps Failed (§§ 9.5, 12.4,
// 9.6). The returned outcome is the only result of a test entry.
func (fb *functionBuilder) finishTest(requested uint8, token lexer.Token) error {
	loc := location(token)
	if err := fb.destroyTemporaries(fb.prepared); err != nil {
		return err
	}
	if err := fb.endFullExpression(); err != nil {
		return err
	}
	if err := fb.leaveArmTemporaries(true, sema.CleanupExitReturn, nil, token); err != nil {
		return err
	}
	if err := fb.leaveBlockExpressionsForTest(token); err != nil {
		return err
	}
	var outcome ValueID
	if requested == TestOutcomeFailed || fb.test.received != nil {
		// The caller of an invocation with recording defers combines the
		// requested outcome with the state cleanup leaves (§ 21.5(10)).
		outcome = fb.testOutcomeConstant(requested, loc).id
	} else {
		failed := fb.result(Operation{Kind: OpStorageLoad, Storage: fb.test.failed, Location: loc}, fb.test.boolType)
		onFailure := fb.testOutcomeConstant(TestOutcomeFailed, loc)
		onSuccess := fb.testOutcomeConstant(requested, loc)
		exit := fb.newBlock()
		parameter := fb.newValue(fb.test.outcomeType, OwnershipImmediate, loc)
		exit.Parameters = []Value{parameter}
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.id}, Successors: []BranchTarget{
			{Block: exit.ID, Arguments: []ValueID{onFailure.id}}, {Block: exit.ID, Arguments: []ValueID{onSuccess.id}},
		}, Location: loc})
		fb.current = exit
		outcome = parameter.ID
	}
	fb.scopesCleaned = nil
	fb.temporaryExit, fb.testExit = true, true
	fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{outcome}, Location: loc})
	fb.temporaryExit, fb.testExit = false, false
	fb.current = nil
	return nil
}

// leaveBlockExpressionsForTest ends, for a test termination inside block
// expression bodies, the temporaries each enclosing level isolated from its
// body, innermost first: the termination leaves the whole invocation, not
// only the block, and its return bypasses the block result channel.
// Rules: rules/tooling/testing.md — §§ 12-14, 17.1, 21.1-21.2;
// rules/memory/destruction.md — § 8(7); rules/foundations/grammar.md — § 67A.
func (fb *functionBuilder) leaveBlockExpressionsForTest(token lexer.Token) error {
	if len(fb.blockExpressions) == 0 {
		return nil
	}
	cleaned := fb.scopesCleaned
	if cleaned == nil {
		cleaned = map[sema.CleanupScopeID]bool{}
	}
	for index := len(fb.blockExpressions) - 1; index >= 0; index-- {
		level := fb.blockExpressions[index]
		if err := fb.destroyTemporaries(level.outerPrepared); err != nil {
			return err
		}
		if err := fb.destroyTemporaries(level.outerTemporaries); err != nil {
			return err
		}
		if err := fb.leaveArmTemporariesIn(level.outerArm, true, sema.CleanupExitReturn, nil, token, cleaned); err != nil {
			return err
		}
	}
	fb.scopesCleaned = cleaned
	return nil
}

// recordTestFailure sets the invocation's monotonic failure state.
// Rules: rules/tooling/testing.md — § 9.5 "Failure state is monotonic".
func (fb *functionBuilder) recordTestFailure(loc Location) {
	set := true
	value := fb.result(Operation{Kind: OpConstBool, Bool: &set, Location: loc}, fb.test.boolType)
	if fb.test.received != nil {
		var place ValueID
		if fb.test.captured != nil {
			place = *fb.test.captured
		} else {
			place = fb.testStatePlace(loc).id
		}
		fb.emit(Operation{Kind: OpPlaceWrite, Operands: []ValueID{place, value.id}, Location: loc})
		return
	}
	fb.emit(Operation{Kind: OpStorageStore, Storage: fb.test.failed, Operands: []ValueID{value.id}, Location: loc})
}

// testOutcomeConstant materializes one encoded test outcome.
// Rules: rules/tooling/testing.md — § 3.3 "Test outcome".
func (fb *functionBuilder) testOutcomeConstant(outcome uint8, loc Location) builtValue {
	return fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(int64(outcome)), Location: loc}, fb.test.outcomeType)
}

// emitTestEvent emits one logical event with its compact AssertionId and,
// when it has one, its runtime message.
// Rules: rules/tooling/testing.md — §§ 15.1, 16.1, 17.1, 35.4.
func (fb *functionBuilder) emitTestEvent(kind TestEventKind, assertion uint32, message []ValueID, loc Location) {
	fb.emit(Operation{Kind: OpTestEvent, Operands: message, TestEvent: &TestEventFacts{Kind: kind, Assertion: assertion, Text: len(message) != 0}, Location: loc})
}

// testAssertion registers the host-side metadata of one event site and
// returns its compact AssertionId. A literal message is host metadata; any
// other message is marked as carried by the event (testing.md §§ 35.4, 36).
func (fb *functionBuilder) testAssertion(kind TestEventKind, token lexer.Token, message ast.Expression) uint32 {
	assertion := TestAssertion{Kind: kind, Location: location(token)}
	if literal, ok := message.(*ast.StringLiteral); ok {
		assertion.Message, assertion.HasMessage = literal.Value, true
	} else if message != nil {
		assertion.RuntimeMessage = true
	}
	entry := fb.test.entry
	assertion.ID = uint32(len(entry.Assertions) + 1)
	entry.Assertions = append(entry.Assertions, assertion)
	return assertion.ID
}

// testingMessage evaluates a runtime text of a testing operation once and
// returns it as the event's trailing operand; a missing or literal text has
// none.
// Rules: rules/tooling/testing.md — §§ 13-18, 22.3, 35.4, 36.3-36.4.
func (fb *functionBuilder) testingMessage(message ast.Expression, token lexer.Token) ([]ValueID, error) {
	if _, literal := message.(*ast.StringLiteral); message == nil || literal {
		return nil, nil
	}
	value, err := fb.buildStringOperand(message, token)
	if err != nil {
		return nil, err
	}
	if typeHasKind(fb.owner.module.Types, value.typ, TypeReference) {
		if value, err = fb.readStringThroughReceiver(value, 0, token); err != nil {
			return nil, err
		}
	}
	if !fb.isStringValueType(value.typ) {
		return nil, fb.unsupported("testing text that is not a string value", token)
	}
	return []ValueID{value.id}, nil
}

// testingOperationToken is the operation name token (`Pass` in
// `testing.Pass()`), where Sema keys the operation's cleanup exit.
// Rules: rules/tooling/testing.md — § 21.1 "Cleanup applies".
func testingOperationToken(call *ast.CallExpression) lexer.Token {
	if member, ok := call.Callee.(*ast.MemberExpression); ok && member != nil && member.Property != nil {
		return member.Property.Token
	}
	return call.Token
}

// verifyTestEntry checks a test entry's explicit metadata, signature and
// failure state, and a subtest body's link to its root test (testing.md
// §§ 22.4, 33.1–33.3).
func verifyTestEntry(module *Module, fn *Function, storages map[StorageID]Storage) error {
	entry := fn.Test
	failure := StorageID(0)
	switch {
	case entry != nil && fn.Subtest != nil:
		return fmt.Errorf("function is both a test entry and a subtest body")
	case entry != nil:
		if entry.ID == 0 || entry.Module == "" || entry.Name == "" || len(entry.Path) == 0 || entry.Source.File == "" || entry.Source.Line == 0 {
			return fmt.Errorf("test entry without complete identity metadata")
		}
		if entry.Module != module.Identity {
			return fmt.Errorf("test entry of module %q in module %q", entry.Module, module.Identity)
		}
		// A test entry is an entry root: it creates its target allocation
		// context itself (P19 § 60) and the harness calls it without inputs.
		if len(fn.Parameters) != 0 {
			return fmt.Errorf("test entry has inputs; an entry root creates its own allocation context")
		}
		for index, assertion := range entry.Assertions {
			if assertion.ID != uint32(index+1) || !validTestEventKind(assertion.Kind) {
				return fmt.Errorf("invalid test assertion metadata %d", index+1)
			}
		}
		for index, subtest := range entry.Subtests {
			if subtest.ID != uint32(index+1) || subtest.Parent >= subtest.ID || (subtest.Name == "") != subtest.RuntimeName {
				return fmt.Errorf("invalid subtest metadata %d", index+1)
			}
		}
		failure = entry.FailureStorage
	case fn.Subtest != nil:
		for _, candidate := range module.Functions {
			if candidate.Test != nil && candidate.Test.ID == fn.Subtest.Test {
				entry = candidate.Test
			}
		}
		received := fn.Subtest.Received
		if entry == nil || fn.Subtest.Site == 0 && !received || int(fn.Subtest.Site) > len(entry.Subtests) {
			return fmt.Errorf("subtest body without its root test or site")
		}
		failure = fn.Subtest.FailureStorage
	default:
		return nil
	}
	if fn.Extern || fn.Imported || fn.ABI != "" || fn.LinkName != "" {
		return fmt.Errorf("test entry must be an internal Sec function")
	}
	if !isExactUnsignedIntegerType(module.Types, fn.ReturnType, 8) {
		return fmt.Errorf("test entry must return its uint8 outcome")
	}
	received := fn.Subtest != nil && fn.Subtest.Received
	if received {
		if err := verifyReceivedTestState(module, fn); err != nil {
			return err
		}
	}
	storage, ok := storages[failure]
	if received && failure != 0 {
		return fmt.Errorf("invocation body with two failure states")
	}
	if !received && (!ok || !storage.Mutable || !typeHasKind(module.Types, storage.Type, TypeBool)) {
		return fmt.Errorf("test entry without a mutable bool failure storage")
	}
	return visitTestOperations(fn.Blocks, func(op Operation, deferred bool) error {
		if !received && op.Kind == OpStorageStore && op.Storage == failure {
			// The failure state is monotonic: only a constant true is stored.
			if !storesConstantTrue(fn, op) {
				return fmt.Errorf("test failure state may only change to true")
			}
		}
		if op.Kind != OpTestEvent || op.TestEvent == nil {
			return nil
		}
		if deferred && (!received || op.TestEvent.Kind != TestEventExpectFailed && op.TestEvent.Kind != TestEventLog) {
			// § 21.5(13): only a non-terminal record happens during cleanup.
			return fmt.Errorf("test.event %s in a deferred block", op.TestEvent.Kind)
		}
		if isSubtestEvent(op.TestEvent.Kind) {
			if op.TestEvent.Subtest == 0 || int(op.TestEvent.Subtest) > len(entry.Subtests) {
				return fmt.Errorf("test.event names unknown subtest %d", op.TestEvent.Subtest)
			}
			return nil
		}
		if op.TestEvent.Assertion == 0 || int(op.TestEvent.Assertion) > len(entry.Assertions) || entry.Assertions[op.TestEvent.Assertion-1].Kind != op.TestEvent.Kind {
			return fmt.Errorf("test.event names unknown assertion %d", op.TestEvent.Assertion)
		}
		return nil
	})
}

// verifyTestEvent checks the shape of one test.event operation: an
// unexpected-error event carries the propagated error value and a
// subtest-finished event the child's outcome; a runtime text comes last.
// Rules: rules/tooling/testing.md — §§ 10.2-10.3, 22.4-22.5, 33.2, 35.4.
func verifyTestEvent(types *TypeTable, fn *Function, op Operation, values map[ValueID]Value) error {
	if fn.Test == nil && fn.Subtest == nil && !fn.recordsTest {
		return fmt.Errorf("test.event outside a test entry")
	}
	if op.TestEvent == nil {
		return fmt.Errorf("invalid test.event")
	}
	kind, carried, operands := op.TestEvent.Kind, len(op.Operands), 0
	if op.TestEvent.Text {
		if kind == TestEventUnexpectedError || kind == TestEventSubtestFinished || carried == 0 || !typeHasKind(types, values[op.Operands[carried-1]].Type, TypeString) {
			return fmt.Errorf("test.event %s without its runtime text", kind)
		}
		carried--
	}
	switch kind {
	case TestEventUnexpectedError:
		// A union error's identity may be followed by its scalar payload.
		operands = 1
		if carried == 2 {
			operands = 2
		}
	case TestEventSubtestFinished:
		operands = 1
	case TestEventExpectFailed, TestEventRequireFailed:
		// An equality failure may carry its expected and actual values.
		if carried == 2 {
			operands = 2
		}
	}
	if !validTestEventKind(kind) && !isSubtestEvent(kind) || carried != operands || len(op.Results) != 0 || len(op.Successors) != 0 {
		return fmt.Errorf("invalid test.event")
	}
	return nil
}

// validTestEventKind accepts the logical test events of Sec 0.1.
// Rules: rules/tooling/testing.md — §§ 12–17.
func validTestEventKind(kind TestEventKind) bool {
	switch kind {
	case TestEventExpectFailed, TestEventRequireFailed, TestEventFail, TestEventSkip, TestEventLog, TestEventUnexpectedError:
		return true
	}
	return false
}

// isSubtestEvent reports the events that bracket a subtest invocation.
// Rules: rules/tooling/testing.md — §§ 22.4, 36.1.
func isSubtestEvent(kind TestEventKind) bool {
	return kind == TestEventSubtestStarted || kind == TestEventSubtestFinished
}

// storesConstantTrue reports a storage.store whose operand is a const.bool
// true defined in the same function.
// Rules: rules/tooling/testing.md — § 9.5 "Failure state is monotonic".
func storesConstantTrue(fn *Function, store Operation) bool {
	if len(store.Operands) != 1 {
		return false
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpConstBool && len(op.Results) == 1 && op.Results[0].ID == store.Operands[0] {
				return op.Bool != nil && *op.Bool
			}
		}
	}
	return false
}

// failAtTestBoundary ends the current test invocation on the failure edge of
// a try whose Err propagates to the test boundary: it reports the error value
// as an unexpected error, ends an owned error, and returns Failed through the
// invocation's ordinary cleanup. ret carries the edge's return marks; its
// location must be the try's Sema cleanup exit (or an aliased propagation).
// Rules: rules/tooling/testing.md — §§ 10.1-10.3, 21.1;
// rules/errors/errorhandling.md — § 41 "Test propagation boundary".
func (fb *functionBuilder) failAtTestBoundary(errorValue builtValue, ret Operation) error {
	if fb.test == nil {
		return fb.unsupported("try propagation to a test boundary outside a test entry", lexer.Token{File: ret.Location.File, Line: ret.Location.Line, Column: ret.Location.Column})
	}
	loc := ret.Location
	token := lexer.Token{File: loc.File, Line: loc.Line, Column: loc.Column}
	errorType, known := fb.owner.semaTypes[errorValue.typ]
	if !known {
		return fb.unsupported("test-boundary error without a resolved type", token)
	}
	entry := fb.test.entry
	assertion := TestAssertion{ID: uint32(len(entry.Assertions) + 1), Kind: TestEventUnexpectedError, Location: loc, ErrorType: sema.TypeDisplayName(errorType), ErrorTypeID: errorValue.typ}
	if definition, ok := unionDefinitionOf(fb.owner.module, errorValue.typ); ok && len(definition.Variants) > 0 {
		for _, variant := range definition.Variants {
			assertion.ErrorVariants = append(assertion.ErrorVariants, variant.Name)
			if format, scalar := unionErrorPayloadFormat(fb.owner.module, variant); scalar {
				if assertion.ErrorPayloads == nil {
					assertion.ErrorPayloads = map[uint32]TestValueFormat{}
				}
				assertion.ErrorPayloads[uint32(variant.Index)] = format
			}
		}
		entry.Assertions = append(entry.Assertions, assertion)
		if err := fb.reportUnionError(errorValue, definition, assertion, loc); err != nil {
			return err
		}
	} else {
		entry.Assertions = append(entry.Assertions, assertion)
		fb.emit(Operation{Kind: OpTestEvent, Operands: []ValueID{errorValue.id}, TestEvent: &TestEventFacts{Kind: TestEventUnexpectedError, Assertion: assertion.ID}, Location: loc})
	}
	if !fb.owner.triviallyDestructible(errorType) {
		if err := fb.destroyFreshSubject(errorValue, errorType, token); err != nil {
			return err
		}
	}
	ret.Kind = OpReturn
	ret.Operands = []ValueID{fb.testOutcomeConstant(TestOutcomeFailed, loc).id}
	fb.emit(ret)
	fb.current = nil
	return nil
}

// unionErrorPayloadFormat reports the transport format of a variant's
// single scalar payload; other variants report their identity only.
// Rules: rules/tooling/testing.md — §§ 10.3, 19.1-19.3.
func unionErrorPayloadFormat(module *Module, variant UnionVariantDefinition) (TestValueFormat, bool) {
	if variant.Kind != UnionVariantSingle || variant.Payload == 0 {
		return TestValueFormat{}, false
	}
	// A string payload has no 64-bit pattern; its variant name is reported.
	format, ok := testValueFormat(module, variant.Payload)
	return format, ok && format.Kind != TestValueString
}

// reportUnionError reports a union error reaching the test boundary by its
// variant: one union.is-variant test per variant guards a report block whose
// unexpected-error event carries the variant index and, for a scalar
// payload, that payload copied out of the guarded variant. The value itself
// is observed, never consumed, so its ordinary cleanup follows in the join
// block that becomes current.
// Rules: rules/tooling/testing.md — §§ 10.2-10.3, 19.1-19.3, 36.1; rules/errors/errorhandling.md — § 41.
func (fb *functionBuilder) reportUnionError(errorValue builtValue, definition UnionDefinition, assertion TestAssertion, loc Location) error {
	identityType, err := fb.owner.internType(sema.Type{Name: "uint32", Kind: sema.UintType})
	if err != nil {
		return err
	}
	join := fb.newBlock()
	report := func(index int, payloaded bool) {
		identity := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(int64(index)), Location: loc}, identityType)
		operands := []ValueID{identity.id}
		if payloaded {
			variant := definition.Variants[index]
			payload := fb.result(Operation{Kind: OpUnionUnwrapPayload, Operands: []ValueID{errorValue.id}, UnionVariant: variant.Index,
				PayloadActions: []UnionPayloadAction{UnionPayloadCopyTrivial}, Location: loc}, variant.Payload)
			operands = append(operands, payload.id)
		}
		fb.emit(Operation{Kind: OpTestEvent, Operands: operands, TestEvent: &TestEventFacts{Kind: TestEventUnexpectedError, Assertion: assertion.ID}, Location: loc})
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID}}, Location: loc})
	}
	last := len(definition.Variants) - 1
	for index := range definition.Variants {
		_, payloaded := assertion.ErrorPayloads[uint32(index)]
		if index == last && !payloaded {
			report(index, false)
			break
		}
		// A projected payload needs its own guarded path; the last variant's
		// unmatched edge cannot be taken and reports its identity only.
		matches := fb.result(Operation{Kind: OpUnionIsVariant, Operands: []ValueID{errorValue.id}, UnionVariant: UnionVariantIndex(index), Location: loc}, fb.test.boolType)
		guarded, next := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{matches.id}, Successors: []BranchTarget{{Block: guarded.ID}, {Block: next.ID}}, Location: loc})
		fb.current = guarded
		report(index, payloaded)
		fb.current = next
		if index == last {
			report(index, false)
		}
	}
	fb.current = join
	return nil
}
