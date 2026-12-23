package semantic

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// buildTestEntrySource analyzes source as a *_test.sec file under a
// TestCompilationPlan and builds its test entries.
func buildTestEntrySource(t *testing.T, source string) (*Module, error) {
	t.Helper()
	parsed := parser.New(lexer.NewWithFile(source, "entries_test.sec")).Parse()
	if parsed.HasErrors {
		t.Fatalf("parse errors: %+v", parsed.Diagnostics)
	}
	analyzer := sema.NewAnalyzer()
	analyzer.SetCompilationMode(sema.CompilationTest)
	if errs := analyzer.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatalf("sema errors: %v", errs)
	}
	return Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "entries", SourceFiles: []string{"entries_test.sec"}, MaxPackage: 20, Tests: true})
}

func testEntryNamed(t *testing.T, module *Module, name string) *Function {
	t.Helper()
	for _, fn := range module.Functions {
		if fn.Test != nil && fn.Test.Name == name {
			return fn
		}
	}
	t.Fatalf("no test entry %q in\n%s", name, Format(module))
	return nil
}

func countOps(fn *Function, kind OpKind) int {
	count := 0
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == kind {
				count++
			}
		}
	}
	return count
}

func testEvents(fn *Function) []TestEventKind {
	var events []TestEventKind
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpTestEvent {
				events = append(events, op.TestEvent.Kind)
			}
		}
	}
	return events
}

// TestTestEntriesCarryExplicitMetadata checks that each valid test body
// becomes a parameterless uint8-outcome function carrying its identity,
// compact TestId and failure state, and that production builds have none.
// Rules: rules/tooling/testing.md — §§ 9.2, 9.3, 33.1–33.3.
func TestTestEntriesCarryExplicitMetadata(t *testing.T) {
	module, err := buildTestEntrySource(t, `module entries

fn Helper() int {
    return 2
}

test "first case" {
    let value := Helper()
    discard value
}

test "returns early" {
    return
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	first := testEntryNamed(t, module, "first case")
	second := testEntryNamed(t, module, "returns early")
	if first.Test.ID != 1 || second.Test.ID != 2 {
		t.Fatalf("compact TestIds = %d, %d", first.Test.ID, second.Test.ID)
	}
	if first.Test.Module != "entries" || len(first.Test.Path) != 1 || first.Test.Path[0] != "first case" || first.Test.Source.File != "entries_test.sec" || first.Test.Source.Line != 7 {
		t.Fatalf("metadata = %+v", first.Test)
	}
	if len(first.Parameters) != 0 || !isExactUnsignedIntegerType(module.Types, first.ReturnType, 8) || first.LinkName != "" {
		t.Fatalf("signature: params=%d return=%d link=%q", len(first.Parameters), first.ReturnType, first.LinkName)
	}
	for _, fn := range []*Function{first, second} {
		if countOps(fn, OpReturn) != 1 || countOps(fn, OpStorageStore) != 0 {
			t.Fatalf("%s: want one outcome return and no failure store\n%s", fn.Test.Name, Format(module))
		}
	}
	// A production build of the same program never builds test entries.
	parsed := parser.New(lexer.NewWithFile("module entries\nfn Helper() int {\n    return 2\n}\n", "entries.sec")).Parse()
	analyzer := sema.NewAnalyzer()
	if errs := analyzer.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	if _, err := Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "entries", MaxPackage: 20, Tests: true}); err == nil || !strings.Contains(err.Error(), "TestCompilationPlan") {
		t.Fatalf("test entries outside a test compilation: %v", err)
	}
}

// TestTestEntrySelectionKeepsTestIds builds only the selected test entries;
// a TestId is the position among all valid tests, never of the selection.
// Rules: rules/tooling/testing.md — §§ 28.6-28.7, 33.1, 34.4.
func TestTestEntrySelectionKeepsTestIds(t *testing.T) {
	source := "module entries\n\ntest \"one\" {\n}\n\ntest \"two\" {\n}\n\ntest \"three\" {\n}\n"
	parsed := parser.New(lexer.NewWithFile(source, "entries_test.sec")).Parse()
	analyzer := sema.NewAnalyzer()
	analyzer.SetCompilationMode(sema.CompilationTest)
	if errs := analyzer.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	module, err := Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "entries", SourceFiles: []string{"entries_test.sec"}, MaxPackage: 20, Tests: true,
		TestSelection: func(identity sema.TestIdentity) bool { return identity.Path[0] != "two" }})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]uint32{}
	for _, fn := range module.Functions {
		if fn.Test != nil {
			ids[fn.Test.Name] = fn.Test.ID
		}
	}
	if len(ids) != 2 || ids["one"] != 1 || ids["three"] != 3 {
		t.Fatalf("selected entries = %v", ids)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
}

// TestTestEntryFailureStateAndTerminations checks Expect (record and
// continue), Require (record and end Failed), Fail, Skip, Pass and Log.
// Rules: rules/tooling/testing.md — §§ 9.5, 9.6, 12–17, 21.1.
func TestTestEntryFailureStateAndTerminations(t *testing.T) {
	module, err := buildTestEntrySource(t, `module entries

test "expectations" {
    let value := 3
    testing.Expect(value == 3)
    testing.Expect(value > 4, "too small")
    testing.Log("still running")
    testing.Require(value != 0)
}

test "terminations" {
    let flag := true
    if flag {
        testing.Pass()
    }
    if !flag {
        testing.Skip("not this time")
    }
    testing.Fail("unreachable in practice")
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	expectations := testEntryNamed(t, module, "expectations")
	text := Format(module)
	for _, want := range []string{`test #1 module="entries" path=["expectations"] name="expectations"`, `#2 expect-failed message="too small"`, "test.event require-failed assertion=#4"} {
		if !strings.Contains(text, want) {
			t.Fatalf("printed IR lacks %q\n%s", want, text)
		}
	}
	if got := testEvents(expectations); strings.Join(eventStrings(got), ",") != "expect-failed,expect-failed,log,require-failed" {
		t.Fatalf("events = %v", got)
	}
	if len(expectations.Test.Assertions) != 4 || !expectations.Test.Assertions[1].HasMessage || expectations.Test.Assertions[1].Message != "too small" || expectations.Test.Assertions[0].HasMessage {
		t.Fatalf("assertions = %+v", expectations.Test.Assertions)
	}
	// Two Expect failures and the Require failure set the failure state; the
	// Require failure and normal completion return.
	if stores, returns := countOps(expectations, OpStorageStore), countOps(expectations, OpReturn); stores != 3 || returns != 2 {
		t.Fatalf("stores=%d returns=%d\n%s", stores, returns, Format(module))
	}
	terminations := testEntryNamed(t, module, "terminations")
	if got := testEvents(terminations); strings.Join(eventStrings(got), ",") != "skip,fail" {
		t.Fatalf("events = %v", got)
	}
	if returns := countOps(terminations, OpReturn); returns != 3 {
		t.Fatalf("returns=%d\n%s", returns, Format(module))
	}
}

// TestTestEntryTerminationRunsCleanup checks that terminating testing
// operations and bare return run the invocation's ordinary cleanup.
// Rules: rules/tooling/testing.md — §§ 21.1–21.3.
func TestTestEntryTerminationRunsCleanup(t *testing.T) {
	module, err := buildTestEntrySource(t, `module entries

fn Note() void {}

fn Flag() bool {
    return true
}

test "cleans up" {
    defer {
        Note()
    }
    let flag := Flag()
    if flag {
        testing.Require(false, "stop")
    }
    if !flag {
        return
    }
    testing.Skip("done")
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	fn := testEntryNamed(t, module, "cleans up")
	if returns, cleanups := countOps(fn, OpReturn), countOps(fn, OpCleanupRunFunction); returns != 3 || cleanups != returns {
		t.Fatalf("returns=%d cleanup.run-function=%d\n%s", returns, cleanups, Format(module))
	}
}

// TestTestEntryVerifierRejectsMissingMetadata checks the negative verifier
// boundary for test entries and test.event.
// Rules: rules/tooling/testing.md — §§ 33.1–33.3.
func TestTestEntryVerifierRejectsMissingMetadata(t *testing.T) {
	build := func() (*Module, *Function) {
		module, err := buildTestEntrySource(t, "module entries\n\ntest \"one\" {\n    testing.Expect(false)\n}\n")
		if err != nil {
			t.Fatal(err)
		}
		return module, testEntryNamed(t, module, "one")
	}
	for name, mutate := range map[string]func(*Module, *Function){
		"missing identity":   func(_ *Module, fn *Function) { fn.Test.Path = nil },
		"zero TestId":        func(_ *Module, fn *Function) { fn.Test.ID = 0 },
		"link name":          func(_ *Module, fn *Function) { fn.LinkName = "main" },
		"missing failure":    func(_ *Module, fn *Function) { fn.Test.FailureStorage = 99 },
		"unknown assertion":  func(_ *Module, fn *Function) { fn.Test.Assertions = nil },
		"event outside test": func(_ *Module, fn *Function) { fn.Test = nil },
		"failure reset": func(_ *Module, fn *Function) {
			for _, block := range fn.Blocks {
				for index, op := range block.Operations {
					if op.Kind == OpConstBool && *op.Bool {
						reset := false
						block.Operations[index].Bool = &reset
					}
				}
			}
		},
	} {
		module, fn := build()
		mutate(module, fn)
		if err := Verify(module); err == nil {
			t.Fatalf("%s: verifier accepted\n%s", name, Format(module))
		}
	}
	// A test entry is an entry root that creates its own allocation context
	// (P19 § 60): no input, not even a hidden context, reaches it.
	module, fn := build()
	failed := fn.Test.FailureStorage
	var flagType TypeID
	for _, storage := range fn.Storages {
		if storage.ID == failed {
			flagType = storage.Type
		}
	}
	fn.Parameters = append(fn.Parameters, Parameter{Name: "flag", Value: Value{ID: 9999, Type: flagType, Ownership: OwnershipImmediate}})
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "test entry has inputs") {
		t.Fatalf("input: %v", err)
	}
	fn.Parameters[0].HiddenAllocationContext = true
	fn.Parameters[0].Value.Ownership = OwnershipCompilerTemporary
	if err := Verify(module); err == nil {
		t.Fatalf("hidden input accepted\n%s", Format(module))
	}
}

const equalitySource = `module entries

enum Color {
    Red,
    Green,
}

fn Next() int {
    return 4
}

fn Pick() Color {
    return Color.Green
}

test "equal" {
    testing.ExpectEqual(4, Next())
    let small: uint8 := 3
    testing.ExpectEqual(3, small, "small")
    testing.ExpectEqual(Color.Red, Pick())
    testing.RequireEqual(Next(), 5, "require")
    testing.Log("after")
}
`

// TestTestEntryEqualityExpectations lowers ExpectEqual (record and continue)
// and RequireEqual (record and end Failed) over Sema's equality plan: each
// operand is evaluated exactly once in expected-then-actual order and
// compared with the ordinary == operator of its type (shaped literals, enum
// identity), and the failure site records that the values were not equal
// and the compared type.
// Rules: rules/tooling/testing.md — §§ 18.1-18.6, 19.4.
func TestTestEntryEqualityExpectations(t *testing.T) {
	module, err := buildTestEntrySource(t, equalitySource)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	fn := testEntryNamed(t, module, "equal")
	if calls := countOps(fn, OpDirectCall); calls != 3 {
		t.Fatalf("operand calls = %d, want 3 (each operand once)\n%s", calls, Format(module))
	}
	want := []struct {
		kind    TestEventKind
		typ     string
		message string
	}{
		{TestEventExpectFailed, "int", ""},
		{TestEventExpectFailed, "uint8", "small"},
		{TestEventExpectFailed, "Color", ""},
		{TestEventRequireFailed, "int", "require"},
	}
	assertions := fn.Test.Assertions
	if len(assertions) != len(want)+1 {
		t.Fatalf("assertions = %+v", assertions)
	}
	for index, expected := range want {
		got := assertions[index]
		if got.Kind != expected.kind || !got.Equality || got.ComparedType != expected.typ || got.Message != expected.message {
			t.Fatalf("assertion %d = %+v, want %+v", index+1, got, expected)
		}
	}
	// Each failure event carries the expected and actual values the single
	// evaluation established, with the format the host renders them by.
	formats := []TestValueKind{TestValueSigned, TestValueUnsigned, TestValueEnum, TestValueSigned}
	for index, kind := range formats {
		if values := assertions[index].Values; values == nil || values.Kind != kind || (kind == TestValueUnsigned && values.Bits != 8) || (kind == TestValueEnum && values.Enum == 0) {
			t.Fatalf("assertion %d values = %+v, want %s", index+1, values, kind)
		}
	}
	carrying := 0
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpTestEvent && len(op.Operands) == 2 {
				carrying++
			}
		}
	}
	if carrying != len(formats) {
		t.Fatalf("value-carrying events = %d, want %d\n%s", carrying, len(formats), Format(module))
	}
	if log := assertions[len(want)]; log.Equality || log.Kind != TestEventLog {
		t.Fatalf("log assertion = %+v", log)
	}
	text := Format(module)
	for _, op := range []string{"int.compare eq", "enum.compare eq"} {
		if !strings.Contains(text, op) {
			t.Fatalf("missing %s comparison in\n%s", op, text)
		}
	}
	// The second Next() call is the expected operand of RequireEqual: it
	// comes after the three ExpectEqual checks and before its comparison.
	if countOps(fn, OpTestEvent) != 5 {
		t.Fatalf("test events = %d\n%s", countOps(fn, OpTestEvent), text)
	}
}

const blockTerminationSource = `module entries

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Make(id: int) Token {
    return Token { id: id }
}

fn Use(-> t: Token, value: int) int {
    let id := t.id
    discard t
    return id + value
}

fn Flag(value: bool) bool {
    return value
}

test "blocks" {
    let value := {
        let inner := {
            if Flag(false) {
                testing.Fail("inner")
            }
            testing.Require(Flag(true), "required")
            return 1
        }
        return inner + 1
    }
    let used := Use(Make(value), {
        if Flag(false) {
            testing.Skip("skipped")
        }
        return 2
    })
    testing.Expect(used == 4)
}
`

// TestTestEntryTerminationLeavesBlockExpressions ends the test invocation
// from inside block expression bodies: Fail, Require and Skip return from the
// test entry instead of completing their block, after ending the temporaries
// every enclosing level isolated from the body (here the owned Make(value)
// argument pending around the block).
// Rules: rules/tooling/testing.md — §§ 12-14, 17.1, 21.1-21.2;
// rules/foundations/grammar.md — § 67A.
func TestTestEntryTerminationLeavesBlockExpressions(t *testing.T) {
	module, err := buildTestEntrySource(t, blockTerminationSource)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	fn := testEntryNamed(t, module, "blocks")
	// Fail, Require and Skip each return Failed/Skipped from the entry; the
	// fallthrough returns the final outcome.
	if returns := countOps(fn, OpReturn); returns != 4 {
		t.Fatalf("returns = %d, want 4\n%s", returns, Format(module))
	}
	// The Skip edge ends the pending Make(value) argument before it leaves.
	skipped := false
	for _, block := range fn.Blocks {
		event := false
		for _, op := range block.Operations {
			if op.Kind == OpTestEvent && op.TestEvent.Kind == TestEventSkip {
				event = true
			}
			if event && op.Kind == OpOwnDestroyValue && op.Ownership != nil && op.Ownership.Cause == "temporary-end" {
				skipped = true
			}
			if op.Kind == OpBranch && op.BlockExpressionID != 0 && event {
				t.Fatalf("Skip completes its block instead of the test\n%s", Format(module))
			}
		}
	}
	if !skipped {
		t.Fatalf("Skip inside the argument block leaves without ending the pending Make(value) temporary\n%s", Format(module))
	}
}

// A runtime message or subtest name is evaluated once and carried by its
// event; the string values of a failed equality travel the same way.
// Rules: rules/tooling/testing.md — §§ 12-18, 19.2, 22.3, 22.10.
func TestTestEntryRuntimeTexts(t *testing.T) {
	module, err := buildTestEntrySource(t, `module entries

test "texts" {
    let text := "a"
    testing.Log(text)
    testing.Expect(text == "b", text)
    testing.ExpectEqual("b", text, text)
    testing.Run(text, fn() void {})
    testing.Run("", fn() void {})
    testing.Skip(text)
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	operands := map[TestEventKind][]int{}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpTestEvent && op.TestEvent.Text {
					operands[op.TestEvent.Kind] = append(operands[op.TestEvent.Kind], len(op.Operands))
				}
			}
		}
	}
	want := map[TestEventKind][]int{TestEventLog: {1}, TestEventExpectFailed: {1, 3}, TestEventSubtestStarted: {1, 1}, TestEventSkip: {1}}
	if !reflect.DeepEqual(operands, want) {
		t.Fatalf("text operands = %v, want %v\n%s", operands, want, Format(module))
	}
	if text := Format(module); !strings.Contains(text, "message=runtime") || !strings.Contains(text, "name=runtime") {
		t.Fatalf("runtime texts are not printed\n%s", text)
	}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for index := range block.Operations {
				if op := &block.Operations[index]; op.Kind == OpTestEvent && op.TestEvent.Kind == TestEventLog {
					op.Operands = nil
				}
			}
		}
	}
	if Verify(module) == nil {
		t.Fatal("verifier accepted a runtime text without its operand")
	}
}

const subtestMoveSource = `module entries

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Sink(-> t: Token) void {
    discard t
}

fn Flag(value: bool) bool {
    return value
}

test "moves" {
    let token := Token { id: 1 }
    testing.Run("owner", capture(<-token) fn() void {
        testing.Require(Flag(true))
    })
    let mut kept := Token { id: 2 }
    testing.Run("taker", capture(<-kept) fn() void {
        Sink(<-kept)
    })
}
`

// TestSubtestMoveCapturesTransferOwnership moves an owned local into a
// subtest: the parent cancels its registration at the capture and passes the
// value by move; the subtest owns it as an environment field registered at
// entry, destroys it at every exit (also after Require) and cancels the
// registration when the body moves it out (testing.md § 22.4;
// lambda-functions.md §§ 17–18, 23; destruction.md §§ 6.1, 9.2).
func TestSubtestMoveCapturesTransferOwnership(t *testing.T) {
	module, err := buildTestEntrySource(t, subtestMoveSource)
	if err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	functions := map[string]*Function{}
	for _, fn := range module.Functions {
		functions[fn.Name] = fn
	}
	kinds := func(fn *Function) []OpKind {
		var out []OpKind
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				out = append(out, op.Kind)
			}
		}
		return out
	}
	has := func(fn *Function, want ...OpKind) bool {
		got := kinds(fn)
		next := 0
		for _, kind := range got {
			if next < len(want) && kind == want[next] {
				next++
			}
		}
		return next == len(want)
	}
	parent, owner, taker := functions["test#1"], functions["test#1.subtest#1"], functions["test#1.subtest#2"]
	if parent == nil || owner == nil || taker == nil {
		t.Fatalf("functions:\n%s", text)
	}
	if !has(parent, OpCleanupTrackOwned, OpOwnMove, OpCleanupCancel, OpTestEvent, OpDirectCall,
		OpCleanupTrackOwned, OpOwnMoveFromPlace, OpCleanupCancel, OpTestEvent, OpDirectCall) {
		t.Fatalf("parent does not transfer both owners:\n%s", text)
	}
	for _, fn := range []*Function{owner, taker} {
		if len(fn.Parameters) != 1 || fn.Parameters[0].Value.Ownership != OwnershipOwned {
			t.Fatalf("%s parameters = %+v", fn.Name, fn.Parameters)
		}
		if !has(fn, OpOwnInitializePlace, OpCleanupTrackOwned, OpCleanupRunFunction) {
			t.Fatalf("%s does not own its capture:\n%s", fn.Name, text)
		}
	}
	if !has(taker, OpOwnMoveFromPlace, OpCleanupCancel, OpDirectCall) {
		t.Fatalf("taker does not move its capture out:\n%s", text)
	}
	runs := 0
	for _, kind := range kinds(owner) {
		if kind == OpCleanupRunFunction {
			runs++
		}
	}
	if runs < 2 {
		t.Fatalf("owner cleans up on %d exits, want the Require exit and the fallthrough:\n%s", runs, text)
	}
}

const subtestBorrowSource = `module entries

test "borrows" {
    let limit := 3
    let mut count := 0
    testing.Run("reads", capture(ref limit) fn() void {
        testing.Expect(*limit == 3)
    })
    testing.Run("writes", capture(ref mut count) fn() void {
        *count = *count + 1
    })
    testing.Expect(count == 1)
}
`

// TestSubtestBorrowCapturesPassReferences borrows the parent's Place at a ref
// or ref mut capture with Sema's reference plan and passes the reference to
// the subtest function, which receives it as a caller-owned reference
// parameter and reaches the referent through *name; the module verifies
// (testing.md § 22.4; lambda-functions.md §§ 19–20, 23; package15.md §§ 59–60).
func TestSubtestBorrowCapturesPassReferences(t *testing.T) {
	module, err := buildTestEntrySource(t, subtestBorrowSource)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	text := Format(module)
	functions := map[string]*Function{}
	for _, fn := range module.Functions {
		functions[fn.Name] = fn
	}
	for name, want := range map[string]struct {
		borrow OpKind
		action ArgumentAction
		owner  OwnershipClass
	}{
		"test#1.subtest#1": {OpReferenceBorrowShared, ArgumentSharedReference, OwnershipSharedReference},
		"test#1.subtest#2": {OpReferenceBorrowMutable, ArgumentMutableReference, OwnershipMutableReference},
	} {
		child := functions[name]
		if child == nil || len(child.Parameters) != 1 {
			t.Fatalf("%s:\n%s", name, text)
		}
		parameter := child.Parameters[0]
		if parameter.Reference == nil || parameter.Reference.ProofProvenance != "caller-owned-borrow" || parameter.Reference.Provenance != "parameter" || parameter.Value.Ownership != want.owner {
			t.Fatalf("%s parameter = %+v", name, parameter)
		}
		var borrowed, passed bool
		for _, block := range functions["test#1"].Blocks {
			for _, op := range block.Operations {
				if op.Kind == want.borrow && op.Reference != nil && op.Reference.ProofProvenance == "lexical-borrow" {
					borrowed = true
				}
				if op.Kind == OpDirectCall && string(op.Callee) == string(child.ID) && len(op.ArgumentActions) == 1 && op.ArgumentActions[0] == want.action {
					passed = true
				}
			}
		}
		derefs := 0
		for _, block := range child.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpReferenceDerefPlace && len(op.Operands) == 1 && op.Operands[0] == parameter.Value.ID {
					derefs++
				}
			}
		}
		if !borrowed || !passed || derefs == 0 {
			t.Fatalf("%s: borrowed=%t passed=%t derefs=%d\n%s", name, borrowed, passed, derefs, text)
		}
	}
	if !strings.Contains(text, "place.write") {
		t.Fatalf("ref mut capture is not written through:\n%s", text)
	}

	// The native track stops below the reference package explicitly.
	parsed := parser.New(lexer.NewWithFile(subtestBorrowSource, "entries_test.sec")).Parse()
	analyzer := sema.NewAnalyzer()
	analyzer.SetCompilationMode(sema.CompilationTest)
	if errs := analyzer.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	if _, err := Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "entries", SourceFiles: []string{"entries_test.sec"}, MaxPackage: 14, Tests: true}); err == nil || !strings.Contains(err.Error(), "subtest borrow capture") {
		t.Fatalf("package 14 build: %v", err)
	}
}

func eventStrings(events []TestEventKind) []string {
	out := make([]string, len(events))
	for index, event := range events {
		out[index] = string(event)
	}
	return out
}

const testBoundarySource = `module entries

type ParseError enum error {
    Empty,
    Broken,
}

fn Note() void {}

fn Parse(flag: bool) Result[int, ParseError] {
    if flag {
        return Err(ParseError.Empty)
    }
    return Ok(1)
}

test "result" {
    defer {
        Note()
    }
    let value := try Parse(false)
    testing.Expect(value == 1)
}

test "bounds and arithmetic" {
    let values: int[3] := [1, 2, 3]
    let index := try Parse(true)
    let element := try values[index]
    let sum := try element + index
    testing.Expect(sum > 0)
}

test "residual" {
    let value := try Parse(true) {
        Err(ParseError.Broken) => 0
    }
    testing.Expect(value == 0)
}
`

// TestTestBoundaryTryFailsTheInvocation checks that an Err reaching the test
// boundary reports the error value as an unexpected error and returns Failed
// through ordinary cleanup, for Result, bounds, arithmetic and residual
// handler propagation.
// Rules: rules/tooling/testing.md — §§ 10.1–10.3, 21.1;
// rules/errors/errorhandling.md — § 41.
func TestTestBoundaryTryFailsTheInvocation(t *testing.T) {
	module, err := buildTestEntrySource(t, testBoundarySource)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	text := Format(module)
	for name, want := range map[string]int{"result": 1, "bounds and arithmetic": 3, "residual": 1} {
		fn := testEntryNamed(t, module, name)
		unexpected := 0
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpTestEvent && op.TestEvent.Kind == TestEventUnexpectedError {
					unexpected++
					if len(op.Operands) != 1 {
						t.Fatalf("%s: unexpected-error without its error value", name)
					}
				}
				if op.Kind == OpReturn && (len(op.Operands) != 1 || !isExactUnsignedIntegerType(module.Types, valueType(fn, op.Operands[0]), 8)) {
					t.Fatalf("%s: return without a uint8 outcome\n%s", name, text)
				}
			}
		}
		if unexpected != want {
			t.Fatalf("%s: %d unexpected-error events, want %d\n%s", name, unexpected, want, text)
		}
	}
	if !strings.Contains(text, `unexpected-error error="ParseError"`) {
		t.Fatalf("assertion metadata lacks the error identity\n%s", text)
	}
	// The defer of "result" runs on both the Err edge and normal completion.
	if fn := testEntryNamed(t, module, "result"); countOps(fn, OpCleanupRunFunction) != countOps(fn, OpReturn) || countOps(fn, OpReturn) != 2 {
		t.Fatalf("cleanup on test-boundary exits\n%s", text)
	}
}

func valueType(fn *Function, id ValueID) TypeID {
	for _, block := range fn.Blocks {
		for _, parameter := range block.Parameters {
			if parameter.ID == id {
				return parameter.Type
			}
		}
		for _, op := range block.Operations {
			for _, result := range op.Results {
				if result.ID == id {
					return result.Type
				}
			}
		}
	}
	return 0
}

// TestTestBoundaryEndsOwnedError checks that an owned error reaching the test
// boundary is reported, then destroyed exactly once before Failed returns.
// Rules: rules/tooling/testing.md — §§ 10.2, 21.2; rules/memory/destruction.md — § 9.
func TestTestBoundaryEndsOwnedError(t *testing.T) {
	module, err := buildTestEntrySource(t, `module entries

type Handle struct { id: int }
impl Handle { free {
    let n := id
    discard n
} }

type Failure union error {
  Held(Handle)
  Plain
  Code(int)
}

fn Open(flag: bool) Result[int, Failure] {
  if flag { return Err(Failure.Held(Handle { id: 1 })) }
  return Ok(1)
}

test "owned" {
    let value := try Open(true)
    testing.Expect(value == 1)
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	fn := testEntryNamed(t, module, "owned")
	// One guarded report per variant: the event carries the u32 variant
	// index, plus the copied payload for the scalar Code(int) only (LT-D3,
	// LT-D3b); every report joins one block that destroys the union value once.
	var events []Operation
	joins := map[BlockID]bool{}
	for _, block := range fn.Blocks {
		for index, op := range block.Operations {
			if op.Kind != OpTestEvent || op.TestEvent.Kind != TestEventUnexpectedError {
				continue
			}
			events = append(events, op)
			if typ, ok := module.Types.Lookup(valueType(fn, op.Operands[0])); !ok || typ.Kind != TypeUint || typ.BitWidth != 32 {
				t.Fatalf("unexpected-error identity is not a u32 variant index\n%s", Format(module))
			}
			next := block.Operations[index+1]
			if next.Kind != OpBranch {
				t.Fatalf("report does not join\n%s", Format(module))
			}
			joins[next.Successors[0].Block] = true
		}
	}
	payloaded := 0
	for _, event := range events {
		if len(event.Operands) == 2 {
			payloaded++
			if typ, ok := module.Types.Lookup(valueType(fn, event.Operands[1])); !ok || typ.Kind != TypeInt {
				t.Fatalf("payload is not the int of Code\n%s", Format(module))
			}
		}
	}
	if len(events) < 3 || payloaded == 0 || len(joins) != 1 {
		t.Fatalf("%d reports, %d with payload, %d joins\n%s", len(events), payloaded, len(joins), Format(module))
	}
	for join := range joins {
		var block *Block
		for _, candidate := range fn.Blocks {
			if candidate.ID == join {
				block = candidate
			}
		}
		if block == nil || block.Operations[0].Kind != OpOwnDestroyValue || !unionTyped(module, valueType(fn, block.Operations[0].Operands[0])) {
			t.Fatalf("join does not destroy the union error first\n%s", Format(module))
		}
	}
	if countOps(fn, OpOwnDestroyValue) != 1 {
		t.Fatalf("union error destroyed %d times\n%s", countOps(fn, OpOwnDestroyValue), Format(module))
	}
	assertion := fn.Test.Assertions[events[0].TestEvent.Assertion-1]
	if !slices.Equal(assertion.ErrorVariants, []string{"Held", "Plain", "Code"}) || assertion.ErrorType != "Failure" ||
		len(assertion.ErrorPayloads) != 1 || assertion.ErrorPayloads[2].Kind != TestValueSigned {
		t.Fatalf("assertion = %+v", assertion)
	}
}

// TestTestBoundaryFailureSet checks a try over several failure points of
// different error types: each routed failure fails the invocation (no error
// widening is needed at the test boundary).
// Rules: rules/tooling/testing.md — § 10.2; rules/errors/errorhandling.md — §§ 11, 41.
func TestTestBoundaryFailureSet(t *testing.T) {
	module, err := buildTestEntrySource(t, `module entries

fn Index() int {
    return 1
}

test "failure set" {
    let values: int[3] := [1, 2, 3]
    let index := Index()
    let total := try values[index] + index
    testing.Expect(total == 3)
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	fn := testEntryNamed(t, module, "failure set")
	if got := testEvents(fn); len(got) < 3 || got[0] != TestEventUnexpectedError || got[1] != TestEventUnexpectedError {
		t.Fatalf("events = %v\n%s", got, Format(module))
	}
}

// TestTestBoundaryTryAssignment checks that the lowered try-assignment forms
// (fallible element write, fallible property setter, string append) fail the
// invocation at the test boundary instead of building an enclosing Err.
// Rules: rules/tooling/testing.md — §§ 10.1–10.2, 21.1;
// rules/errors/errorhandling.md — §§ 23, 41.
func TestTestBoundaryTryAssignment(t *testing.T) {
	module, err := buildTestEntrySource(t, `module entries

enum SetterError error { Rejected, Other }

type Vehicle struct { speed: int }

impl Vehicle {
    property Speed: int {
        get { return speed }
        try set value SetterError { return Err(SetterError.Rejected) }
    }
}

fn Index() int {
    return 7
}

fn Part() Result[string, StringError] {
    return Err(StringError.OutOfBounds)
}

test "element write" {
    let mut values: int[4] := [1, 2, 3, 4]
    try values[Index()] = 9
    testing.Expect(values[0] == 1)
}

test "property setter" {
    let mut vehicle := Vehicle { speed: 0 }
    try vehicle.Speed = 10
    testing.Log("done")
}

test "string append" {
    let mut text := "a"
    try text += Part()
    discard text
    testing.Log("done")
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	for _, name := range []string{"element write", "property setter", "string append"} {
		fn := testEntryNamed(t, module, name)
		if got := testEvents(fn); !slices.Contains(got, TestEventUnexpectedError) {
			t.Fatalf("%s: events %v\n%s", name, got, Format(module))
		}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpResultErr {
					t.Fatalf("%s: test boundary built an enclosing Err\n%s", name, Format(module))
				}
			}
		}
	}
}

const subtestSource = `module entries

type ParseError enum error {
    Broken,
}

fn Parse(flag: bool) Result[int, ParseError] {
    if flag {
        return Err(ParseError.Broken)
    }
    return Ok(1)
}

fn Flag(value: bool) bool {
    return value
}

test "table" {
    let limit := 3
    let first := testing.Run("first", capture(limit) fn() void {
        testing.Expect(limit == 3)
        let value := try Parse(Flag(false))
        testing.Expect(value == 1)
        if Flag(false) {
            testing.Skip("later")
        }
        testing.Require(Flag(true))
    })
    testing.Expect(first == testing.TestResult.Passed)
    testing.Run("outer", fn() void {
        testing.Run("inner", fn() void {
            testing.Fail("inner fails")
        })
        return
    })
    testing.Log("after")
}
`

// TestSubtestsLowerAsNestedInvocations builds each testing.Run body as an
// internal subtest function with its own failure state and outcome, copy
// captures as parameters, subtest events around the call, child-failure
// propagation and the TestResult value; nested subtests nest their sites.
// Rules: rules/tooling/testing.md — §§ 22.2–22.8, 22.11, 33.1–33.2.
func TestSubtestsLowerAsNestedInvocations(t *testing.T) {
	module, err := buildTestEntrySource(t, subtestSource)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	table := testEntryNamed(t, module, "table")
	if len(table.Test.Subtests) != 3 {
		t.Fatalf("subtest sites = %+v", table.Test.Subtests)
	}
	first, outer, inner := table.Test.Subtests[0], table.Test.Subtests[1], table.Test.Subtests[2]
	if first.Name != "first" || first.Parent != 0 || outer.Name != "outer" || outer.Parent != 0 || inner.Name != "inner" || inner.Parent != outer.ID {
		t.Fatalf("subtest sites = %+v", table.Test.Subtests)
	}
	bodies := map[uint32]*Function{}
	for _, fn := range module.Functions {
		if fn.Subtest != nil {
			bodies[fn.Subtest.Site] = fn
		}
	}
	if len(bodies) != 3 || len(bodies[first.ID].Parameters) != 1 || len(bodies[outer.ID].Parameters) != 0 {
		t.Fatalf("subtest bodies:\n%s", Format(module))
	}
	if got := eventStrings(testEvents(table)); strings.Join(got, ",") != "subtest-started,subtest-finished,expect-failed,subtest-started,subtest-finished,log" {
		t.Fatalf("parent events = %v", got)
	}
	if got := eventStrings(testEvents(bodies[outer.ID])); strings.Join(got, ",") != "subtest-started,subtest-finished" {
		t.Fatalf("outer events = %v", got)
	}
	if got := eventStrings(testEvents(bodies[first.ID])); strings.Join(got, ",") != "expect-failed,unexpected-error,expect-failed,skip,require-failed" {
		t.Fatalf("first events = %v\n%s", got, Format(module))
	}
	// Each failure store of a body targets its own failure state.
	for _, fn := range bodies {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpStorageStore && op.Storage != fn.Subtest.FailureStorage && fn.Storages[0].Name != "limit" {
					t.Fatalf("%s stores outside its failure state", fn.Name)
				}
			}
		}
	}
}

func unionTyped(module *Module, id TypeID) bool {
	_, ok := unionDefinitionOf(module, id)
	return ok
}

// TestDeferredTestRecordsDecideTheOutcomeAfterCleanup checks that a test and
// a subtest whose defers record failures receive the failure state from their
// caller, which reads it after the call, and that the verifier rejects a
// terminal event or a cleared state in the deferred block.
// Rules: rules/tooling/testing.md — §§ 9.5, 21.5(7)-(13), 22.7.
func TestDeferredTestRecordsDecideTheOutcomeAfterCleanup(t *testing.T) {
	build := func() *Module {
		module, err := buildTestEntrySource(t, `module entries

test "deferred" {
    defer { testing.Expect(false) }
    testing.Run("child", fn() void {
        defer { testing.Expect(false) }
    })
    testing.Pass()
}

test "plain" {
    testing.Run("logs", fn() void { testing.Log("x") })
}
`)
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(module); err != nil {
			t.Fatalf("verify: %v\n%s", err, Format(module))
		}
		return module
	}
	module := build()
	received := 0
	for _, fn := range module.Functions {
		if fn.Subtest != nil && fn.Subtest.Received {
			received++
			// The body reads only the state it owns for its child.
			ownedStates := 0
			if fn.Subtest.Site == 0 {
				ownedStates = 1
			}
			if countOps(fn, OpCleanupRunFunction) != countOps(fn, OpReturn) || countOps(fn, OpStorageLoad) != ownedStates {
				t.Fatalf("%s decides its own outcome\n%s", fn.Name, Format(module))
			}
		}
	}
	entry, plain := testEntryNamed(t, module, "deferred"), testEntryNamed(t, module, "plain")
	if received != 2 || countOps(entry, OpDirectCall) != 1 || countOps(entry, OpStorageLoad) != 1 || countOps(entry, OpTestEvent) != 0 {
		t.Fatalf("received = %d\n%s", received, Format(module))
	}
	if plain.Test.FailureStorage == 0 || countOps(plain, OpReferenceBorrowMutable) != 0 {
		t.Fatalf("an ordinary test changed its shape\n%s", Format(module))
	}
	for name, corrupt := range map[string]struct {
		change func(op *Operation)
		want   string
	}{
		"terminal event": {func(op *Operation) {
			if op.Kind == OpTestEvent {
				op.TestEvent.Kind = TestEventRequireFailed
			}
		}, "test.event require-failed in a deferred block"},
		"cleared state": {func(op *Operation) {
			if op.Kind == OpConstBool {
				cleared := false
				op.Bool = &cleared
			}
		}, "test failure state may only change to true"},
	} {
		module := build()
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for _, op := range block.Operations {
					if op.Region == nil {
						continue
					}
					for _, deferred := range op.Region.Blocks {
						for index := range deferred.Operations {
							corrupt.change(&deferred.Operations[index])
						}
					}
				}
			}
		}
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), corrupt.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
