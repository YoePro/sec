package testexec_test

import (
	"context"
	"debug/elf"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	semantic "sec/internal/ir/semantic"
	"sec/internal/lexer"
	secmlir "sec/internal/lowering/secmlir"
	mlirtoolchain "sec/internal/mlir"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
	"sec/internal/testexec"
	"sec/internal/testsupport"
)

const harnessSource = `module harness

type ParseError enum error {
    Empty,
    Broken,
}

fn Parse(flag: bool) Result[int, ParseError] {
    if flag {
        return Err(ParseError.Broken)
    }
    return Ok(4)
}

fn Flag(value: bool) bool {
    return value
}

test "passes" {
    let value := try Parse(false)
    testing.Expect(value == 4)
}

test "expectation fails and continues" {
    testing.Expect(Flag(false), "first")
    testing.Log("still running")
    testing.Expect(Flag(true))
}

test "requirement ends" {
    testing.Require(Flag(false))
    testing.Fail("not reached")
}

test "skips" {
    if Flag(true) {
        testing.Skip("not here")
    }
}

test "pass keeps failure" {
    testing.Expect(Flag(false))
    testing.Pass()
}

test "unexpected error" {
    let value := try Parse(true)
    testing.Expect(value == 4)
}
`

// TestStaticHarnessReportsHostedEvents builds the test entries of a
// *_test.sec module through the single native track with the generated
// static harness, runs it with the hosted provider channel on file
// descriptor 3, and decodes the logical events.
// Rules: rules/tooling/testing.md — §§ 9.5–9.6, 10.2, 12–17, 27.3–27.4, 32,
// 33, 35.4, 36.
func TestStaticHarnessReportsHostedEvents(t *testing.T) {
	events := runStaticHarness(t, harnessSource, "harness", 14)

	type ev = testexec.Event
	want := []ev{
		{Kind: testexec.EventRunStarted, Payload: 6},
		{Kind: testexec.EventTestStarted, Test: 1},
		{Kind: testexec.EventTestFinished, Test: 1, Payload: 0},
		{Kind: testexec.EventTestStarted, Test: 2},
		{Kind: testexec.EventExpectFailed, Test: 2, Assertion: 1},
		{Kind: testexec.EventLog, Test: 2, Assertion: 2},
		{Kind: testexec.EventTestFinished, Test: 2, Payload: 1},
		{Kind: testexec.EventTestStarted, Test: 3},
		{Kind: testexec.EventRequireFailed, Test: 3, Assertion: 1},
		{Kind: testexec.EventTestFinished, Test: 3, Payload: 1},
		{Kind: testexec.EventTestStarted, Test: 4},
		{Kind: testexec.EventSkip, Test: 4, Assertion: 1},
		{Kind: testexec.EventTestFinished, Test: 4, Payload: 2},
		{Kind: testexec.EventTestStarted, Test: 5},
		{Kind: testexec.EventExpectFailed, Test: 5, Assertion: 1},
		{Kind: testexec.EventTestFinished, Test: 5, Payload: 1},
		{Kind: testexec.EventTestStarted, Test: 6},
		{Kind: testexec.EventUnexpectedError, Test: 6, Assertion: 1, Payload: 1},
		{Kind: testexec.EventTestFinished, Test: 6, Payload: 1},
		{Kind: testexec.EventRunFinished, Payload: 6},
	}
	if len(events) != len(want) {
		t.Fatalf("events:\n got %+v\nwant %+v", events, want)
	}
	for index := range want {
		if events[index] != want[index] {
			t.Fatalf("event %d: got %+v want %+v\nall: %+v", index, events[index], want[index], events)
		}
	}
}

const subtestHarnessSource = `module subs

fn Flag(value: bool) bool {
    return value
}

test "table" {
    let limit := 3
    let first := testing.Run("first", capture(limit) fn() void {
        testing.Expect(limit == 3)
        testing.Require(Flag(true))
    })
    testing.Expect(first == testing.TestResult.Passed)
    testing.Run("outer", fn() void {
        testing.Run("inner", fn() void {
            testing.Fail("inner fails")
        })
        testing.Log("outer continues")
    })
    let skipped := testing.Run("skipped", fn() void {
        testing.Skip("not here")
    })
    testing.Expect(skipped == testing.TestResult.Skipped)
}

test "child passes" {
    testing.Run("only", fn() void {
        testing.Expect(Flag(true))
    })
}
`

// TestStaticHarnessReportsSubtests runs testing.Run bodies as nested
// invocations: subtest started/finished events carry the compact site, a
// failed child fails its parent and every enclosing parent, a skipped child
// does not, the parent continues after the call, a copy capture reaches the
// body and the TestResult value reaches the parent.
// Rules: rules/tooling/testing.md — §§ 21, 22.2–22.8, 22.11, 36.
func TestStaticHarnessReportsSubtests(t *testing.T) {
	events := runStaticHarness(t, subtestHarnessSource, "subs", 20)
	type ev = testexec.Event
	assertion := func(kind testexec.EventKind) ev { return ev{Kind: kind, Test: 1} }
	want := []ev{
		{Kind: testexec.EventRunStarted, Payload: 2},
		{Kind: testexec.EventTestStarted, Test: 1},
		{Kind: testexec.EventSubtestStarted, Test: 1, Assertion: 1},
		{Kind: testexec.EventSubtestFinished, Test: 1, Assertion: 1, Payload: 0},
		{Kind: testexec.EventSubtestStarted, Test: 1, Assertion: 2},
		{Kind: testexec.EventSubtestStarted, Test: 1, Assertion: 3},
		assertion(testexec.EventFail),
		{Kind: testexec.EventSubtestFinished, Test: 1, Assertion: 3, Payload: 1},
		assertion(testexec.EventLog),
		{Kind: testexec.EventSubtestFinished, Test: 1, Assertion: 2, Payload: 1},
		{Kind: testexec.EventSubtestStarted, Test: 1, Assertion: 4},
		assertion(testexec.EventSkip),
		{Kind: testexec.EventSubtestFinished, Test: 1, Assertion: 4, Payload: 2},
		{Kind: testexec.EventTestFinished, Test: 1, Payload: 1},
		{Kind: testexec.EventTestStarted, Test: 2},
		{Kind: testexec.EventSubtestStarted, Test: 2, Assertion: 1},
		{Kind: testexec.EventSubtestFinished, Test: 2, Assertion: 1, Payload: 0},
		{Kind: testexec.EventTestFinished, Test: 2, Payload: 0},
		{Kind: testexec.EventRunFinished, Payload: 2},
	}
	if len(events) != len(want) {
		t.Fatalf("events:\n got %+v\nwant %+v", events, want)
	}
	for index, event := range events {
		expected := want[index]
		if expected.Kind != testexec.EventSubtestStarted && expected.Kind != testexec.EventSubtestFinished && expected.Kind >= testexec.EventExpectFailed {
			// Assertion sites are compact ids of the test; only their kind
			// and test are fixed here.
			event.Assertion, event.Payload = 0, 0
		}
		if event != expected {
			t.Fatalf("event %d: got %+v want %+v\nall: %+v", index, events[index], expected, events)
		}
	}
}

// runStaticHarness builds the test entries of one *_test.sec module through
// the single native track with the generated static harness, runs it with the
// hosted provider channel on file descriptor 3 and decodes its events.
func runStaticHarness(t *testing.T, source, module string, maxPackage uint8) []testexec.Event {
	t.Helper()
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("hosted harness transport is linux/amd64 here")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	parsed := parser.New(lexer.NewWithFile(source, module+"_test.sec")).Parse()
	if parsed.HasErrors {
		t.Fatalf("parse: %+v", parsed.Diagnostics)
	}
	analyzer := sema.NewAnalyzer()
	analyzer.SetCompilationMode(sema.CompilationTest)
	if errs := analyzer.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatalf("sema: %v", errs)
	}
	built, err := semantic.Build(parsed.Program, analyzer, semantic.BuildOptions{RequestedModule: module, SourceFiles: []string{module + "_test.sec"}, MaxPackage: maxPackage, Tests: true})
	if err != nil {
		t.Fatal(err)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	text, err := secmlir.Emit(built, plan)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	secPath, dialect, llvm, object, program := filepath.Join(dir, "harness.sec.mlir"), filepath.Join(dir, "llvm.mlir"), filepath.Join(dir, "module.ll"), filepath.Join(dir, "module.o"), filepath.Join(dir, "harness")
	if err := os.WriteFile(secPath, text, 0o644); err != nil {
		t.Fatal(err)
	}
	toolchain := mlirtoolchain.NewToolchain("")
	if err := toolchain.LowerSecTestHarnessToLLVM(secPath, dialect); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if err := toolchain.TranslateToLLVMIR(dialect, llvm); err != nil {
		t.Fatal(err)
	}
	if err := toolchain.CompileObject(llvm, object, "x86_64-pc-linux-gnu"); err != nil {
		t.Fatal(err)
	}
	requireNoHeapImports(t, object)
	if output, err := exec.Command(clang, object, "-o", program).CombinedOutput(); err != nil {
		t.Fatalf("link: %v\n%s", err, output)
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, program)
	command.ExtraFiles = []*os.File{writer} // the child's fd 3
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	data, readErr := io.ReadAll(reader)
	if err := command.Wait(); err != nil {
		t.Fatalf("harness exit: %v", err)
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	events, err := testexec.DecodeEvents(data)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

// requireNoHeapImports checks that the harness object of a test module whose
// tests allocate nothing imports no heap allocator: the generated harness and
// its event transport keep their state in static and stack storage.
// Rules: rules/tooling/testing.md — §§ 36.1, 36.4, 43.7 (no hidden heap
// requirement for the minimal harness).
func requireNoHeapImports(t *testing.T, object string) {
	t.Helper()
	file, err := elf.Open(object)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	symbols, err := file.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	for _, symbol := range symbols {
		if symbol.Section != elf.SHN_UNDEF {
			continue
		}
		switch symbol.Name {
		case "malloc", "calloc", "realloc", "free", "aligned_alloc", "posix_memalign", "memalign", "valloc":
			t.Fatalf("harness object imports heap allocator %s", symbol.Name)
		}
	}
}

// TestDecodeEventsRejectsDamagedStreams keeps a cut or foreign stream from
// being read as results.
// Rules: rules/tooling/testing.md — §§ 36.1, 37.
func TestDecodeEventsRejectsDamagedStreams(t *testing.T) {
	record := []byte{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 3, 0, 0, 0}
	if events, err := testexec.DecodeEvents(record); err != nil || len(events) != 1 || events[0].Payload != 3 {
		t.Fatalf("valid record: %+v %v", events, err)
	}
	if _, err := testexec.DecodeEvents(record[:10]); err == nil {
		t.Fatal("truncated record accepted")
	}
	if _, err := testexec.DecodeEvents(append([]byte{99}, record[1:]...)); err == nil {
		t.Fatal("unknown event kind accepted")
	}
}
