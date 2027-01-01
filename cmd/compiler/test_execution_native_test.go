package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	semantic "sec/internal/ir/semantic"
	"sec/internal/testsupport"
)

const executedTests = `module calc

type CalcError enum error {
    Overflow,
    Broken,
}

fn Check(flag: bool) Result[int, CalcError] {
    if flag {
        return Err(CalcError.Broken)
    }
    return Ok(1)
}

test "adds" {
    testing.Expect(Add(1, 2) == 3)
}

test "fails" {
    testing.Log("about to fail")
    testing.Expect(Add(1, 1) == 3, "one plus one")
}

test "skips" {
    testing.Skip("not on this host")
}

test "unexpected" {
    let value := try Check(true)
    testing.Expect(value == 1)
}
`

const crashingTests = `module calc

fn Zero() int {
    return 0
}

test "first" {
    testing.Expect(Add(1, 1) == 2)
}

test "divides by zero" {
    let value := 10 / Zero()
    testing.Expect(value == 1)
}

test "never reached" {
    testing.Expect(true)
}
`

// TestSecTestRunsTheStaticHarness builds the selected tests of a module into
// the static harness artifact on the single native track, runs it through the
// hosted provider and reports PASS/FAIL/SKIP with failure records, logs, skip
// messages, unexpected-error identities, fail-fast, name selection before
// linking, and a crash as an execution failure attributed to its test.
// Rules: rules/tooling/testing.md — §§ 10.2, 28.6–28.7, 29–31, 32, 34–37.
func TestSecTestRunsTheStaticHarness(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": executedTests})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	for _, want := range []string{
		`PASS          calc "adds"`,
		`FAIL          calc "fails"`,
		"calc_test.sec:21:13: expect-failed: one plus one",
		"log: about to fail",
		`SKIP          calc "skips"`,
		"not on this host",
		`FAIL          calc "unexpected"`,
		"unexpected-error: CalcError.Broken",
		"4 selected: 1 passed, 2 failed, 1 skipped, 0 not run, 0 execution unavailable, 0 execution failed",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in\n%s", want, out.String())
		}
	}

	out.Reset()
	if status := runTestCommand([]string{"--json", "--fail-fast", dir}, &out); status != testExitTestFailure {
		t.Fatalf("fail-fast status = %d\n%s", status, out.String())
	}
	var report testRunReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	statuses := []testStatus{}
	for _, test := range report.Modules[0].Tests {
		statuses = append(statuses, test.Status)
	}
	if want := []testStatus{testPassed, testFailed, testNotRun, testNotRun}; !equalStatuses(statuses, want) || report.Summary.NotRun != 2 {
		t.Fatalf("fail-fast statuses = %v, want %v", statuses, want)
	}
	failed := report.Modules[0].Tests[1]
	if len(failed.Failures) != 1 || failed.Failures[0].Kind != "expect-failed" || failed.Failures[0].Line != 21 || len(failed.Logs) != 1 {
		t.Fatalf("failure record = %+v", failed)
	}

	// Only the selected test is built into the artifact (§ 28.7).
	out.Reset()
	if status := runTestCommand([]string{"--run", "^adds$", dir}, &out); status != testExitSuccess ||
		!strings.Contains(out.String(), "1 selected: 1 passed, 0 failed") {
		t.Fatalf("selected run status = %d\n%s", status, out.String())
	}

	crash := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": crashingTests})
	out.Reset()
	if status := runTestCommand([]string{crash}, &out); status != testExitExecutionFailure {
		t.Fatalf("crash status = %d\n%s", status, out.String())
	}
	for _, want := range []string{
		`PASS          calc "first"`,
		`EXEC FAIL     calc "divides by zero"`,
		"process-crash while this test ran",
		`NOT RUN       calc "never reached"`,
		"1 passed, 0 failed, 0 skipped, 1 not run, 0 execution unavailable, 1 execution failed",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in\n%s", want, out.String())
		}
	}
}

const subtestTests = `module calc

test "table" {
    let base := 2
    testing.Run("adds", capture(base) fn() void {
        testing.Expect(Add(base, 1) == 3)
    })
    let result := testing.Run("breaks", fn() void {
        testing.Expect(Add(1, 1) == 3, "nested failure")
    })
    testing.Expect(result == testing.TestResult.Failed)
    testing.Run("continues", fn() void {
        testing.Run("inner", fn() void {
            testing.Skip("inner skipped")
        })
    })
}

test "repeats" {
    let mut index := 0
    while index < 2 {
        testing.Run("same", capture(index) fn() void {
            testing.Expect(index >= 0)
        })
        index = index + 1
    }
}

test "all children pass" {
    testing.Run("only", fn() void {
        testing.Expect(Add(2, 2) == 4)
    })
}
`

// TestSecTestRunsSubtests executes testing.Run bodies as nested invocations
// of their test through sec test and reports them below their test in start
// order with hierarchical identities and testing.Run source sites, in text
// and JSON: a failed child fails its test and the parent continues, a skipped
// child does not skip it, a duplicate sibling name started in a loop is a
// harness failure of the parent, and fail-fast lets the running test finish
// its remaining subtests before it stops scheduling (testing.md §§ 6.4,
// 22.4–22.9, 29.2, 31.2–31.3).
func TestSecTestRunsSubtests(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": subtestTests})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	text := out.String()
	for _, want := range []string{
		`FAIL          calc "table"`,
		`  PASS          calc "table" / "adds"  `,
		`  FAIL          calc "table" / "breaks"`,
		"calc_test.sec:9:17: expect-failed: nested failure",
		`  PASS          calc "table" / "continues"`,
		`    SKIP          calc "table" / "continues" / "inner"`,
		"inner skipped",
		`FAIL          calc "repeats"`,
		`duplicate-subtest: duplicate sibling subtest name "same"`,
		`  PASS          calc "repeats" / "same"`,
		`PASS          calc "all children pass"`,
		`  PASS          calc "all children pass" / "only"`,
		"3 selected: 1 passed, 2 failed, 0 skipped, 0 not run, 0 execution unavailable, 0 execution failed",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Index(text, `"table" / "adds"`) > strings.Index(text, `"table" / "breaks"`) || strings.Count(text, `"repeats" / "same"`) != 1 {
		t.Fatalf("subtests out of start order or duplicate reported twice:\n%s", text)
	}

	out.Reset()
	if status := runTestCommand([]string{"--json", "--fail-fast", dir}, &out); status != testExitTestFailure {
		t.Fatalf("fail-fast status = %d\n%s", status, out.String())
	}
	var report testRunReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	tests := report.Modules[0].Tests
	if len(tests) != 3 || tests[0].Status != testFailed || tests[1].Status != testNotRun || tests[2].Status != testNotRun {
		t.Fatalf("fail-fast statuses = %+v", tests)
	}
	table := tests[0]
	if len(table.Subtests) != 3 || table.Subtests[2].Name != "continues" || len(table.Subtests[2].Subtests) != 1 {
		t.Fatalf("fail-fast interrupted the running test: %+v", table.Subtests)
	}
	inner := table.Subtests[2].Subtests[0]
	if inner.Status != testSkipped || strings.Join(inner.Identity, "/") != "table/continues/inner" || inner.File == "" || inner.Line != 13 {
		t.Fatalf("nested subtest record = %+v", inner)
	}
	breaks := table.Subtests[1]
	if breaks.Status != testFailed || len(breaks.Failures) != 1 || breaks.Failures[0].Line != 9 || len(table.Failures) != 0 {
		t.Fatalf("failure attribution: breaks=%+v table failures=%+v", breaks, table.Failures)
	}
}

const equalityTests = `module calc

enum Method {
    GET,
    POST,
}

fn Chosen() Method {
    return Method.POST
}

test "kinds" {
    testing.ExpectEqual(Method.GET, Chosen())
    testing.ExpectEqual(true, Add(1, 1) == 3)
    testing.ExpectEqual('a', 'b')
    let negative: int8 := -5
    testing.ExpectEqual(7, negative)
}

test "equal" {
    testing.ExpectEqual(3, Add(1, 2))
}

test "not equal" {
    testing.ExpectEqual(4, Add(1, 2), "sum")
    testing.Log("continues")
    let small: uint8 := 3
    testing.RequireEqual(4, small)
    testing.Log("never")
}
`

// TestSecTestRunsEqualityExpectations runs ExpectEqual and RequireEqual
// through sec test: equal values pass, ExpectEqual records the expected and
// actual values its single evaluation established (integers of several widths
// and signedness, bool, rune, an enum by its semantic case) with the compared
// type and its message and continues, RequireEqual ends the test, in text and
// JSON.
// Rules: rules/tooling/testing.md — §§ 18.2-18.6, 19.1-19.3, 31, 36.
func TestSecTestRunsEqualityExpectations(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": equalityTests})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	text := out.String()
	for _, want := range []string{
		`PASS          calc "equal"`,
		`FAIL          calc "not equal"`,
		"calc_test.sec:25:13: expect-failed: expected 4, actual 3 (type int): sum",
		"calc_test.sec:28:13: require-failed: expected 4, actual 3 (type uint8)",
		"calc_test.sec:13:13: expect-failed: expected Method.GET, actual Method.POST (type Method)",
		"calc_test.sec:14:13: expect-failed: expected true, actual false (type bool)",
		"calc_test.sec:15:13: expect-failed: expected 'a', actual 'b' (type rune)",
		"calc_test.sec:17:13: expect-failed: expected 7, actual -5 (type int8)",
		"log: continues",
		"3 selected: 1 passed, 2 failed",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "log: never") {
		t.Fatalf("RequireEqual did not end the test:\n%s", text)
	}
	out.Reset()
	runTestCommand([]string{"--json", "--run", "^not equal$", dir}, &out)
	var report testRunReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	failures := report.Modules[0].Tests[0].Failures
	if len(failures) != 2 || !failures[0].NotEqual || failures[0].Type != "int" || failures[0].Message != "sum" || failures[0].Expected != "4" || failures[0].Actual != "3" ||
		failures[1].Kind != "require-failed" || !failures[1].NotEqual || failures[1].Type != "uint8" || failures[1].Expected != "4" || failures[1].Actual != "3" {
		t.Fatalf("json failures = %+v", failures)
	}
}

const runtimeTextTests = `module calc

type Row struct {
    name: string,
    left: int,
    sum: int,
}

test "messages" {
    let text := try $"sum {Add(1, 2)}" { Err(_) => "" }
    testing.Log(text)
    testing.Expect(Add(1, 2) == 4, text)
    testing.ExpectEqual("sum 4", text, "compared")
    testing.ExpectEqual(4, Add(1, 2), text)
    testing.ExpectEqual("sum 3", text)
}

test "table" {
    let rows: Row[2] := [Row{name: "åäö", left: 1, sum: 2}, Row{name: "", left: 2, sum: 3}]
    for row in rows {
        testing.Run(row.name, capture(row) fn() void {
            testing.ExpectEqual(row.sum, Add(row.left, 1))
        })
    }
}

test "long" {
    let text: string := try fill('x', 5000) {
        Err(_) => return
    }
    testing.Skip(text)
}
`

// TestSecTestTransportsRuntimeTexts runs messages, string equality values
// and subtest names that exist only at run time through sec test: every byte
// arrives in order, an empty name fails the invocation that requested it and
// a long text is cut with its full size.
// Rules: rules/tooling/testing.md — §§ 12-19, 22.3, 22.10, 31, 36.3-36.4.
func TestSecTestTransportsRuntimeTexts(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": runtimeTextTests})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	text := out.String()
	for _, want := range []string{
		"log: sum 3",
		"calc_test.sec:12:13: expect-failed: sum 3",
		`calc_test.sec:13:13: expect-failed: expected "sum 4", actual "sum 3" (type string): compared`,
		"calc_test.sec:14:13: expect-failed: expected 4, actual 3 (type int): sum 3",
		`"åäö"`,
		"invalid-subtest-name: a subtest name must not be empty",
		strings.Repeat("x", 4096) + "... (5000 bytes)",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "calc_test.sec:15:") || strings.Count(text, "expect-failed") != 3 {
		t.Fatalf("an equal comparison failed:\n%s", text)
	}
}

const deferredRecordTests = `module calc

type Handle struct { id: int }
static let mut Freed: int := 0
impl Handle { free {
    Freed += id
} }

enum ParseError error { Empty }

fn Parse(flag: bool) Result[int, ParseError] {
    if flag { return Err(ParseError.Empty) }
    return Ok(1)
}

test "runtime text" {
    let sum := Add(1, 2)
    defer { testing.Expect(sum == 4, try $"sum {sum}" { Err(_) => "" }) }
}

test "parent" {
    let mut i := 0
    while i < 3 {
        let result := testing.Run(try $"child {i}" { Err(_) => "" }, capture(i) fn() void {
            defer { testing.ExpectEqual(1, i) }
            if i == 2 { testing.Skip("late") }
        })
        testing.Log(try $"child was {result == testing.TestResult.Failed}" { Err(_) => "" })
        i += 1
    }
}

test "nested" {
    defer { testing.Log("outer") }
    testing.Run("outer child", fn() void {
        testing.Run("inner child", fn() void {
            defer { testing.Expect(false, "inner cleanup") }
        })
    })
}

test "owned" {
    let h := Handle { id: 7 }
    defer {
        testing.ExpectEqual(7, h.id)
        testing.ExpectEqual(0, Freed)
    }
}

test "owned freed" { testing.ExpectEqual(7, Freed) }

test "error boundary" {
    defer { testing.Expect(false, "after error") }
    let v := try Parse(true)
    testing.Expect(v == 1)
}

test "require" {
    defer { testing.Log("cleanup") }
    testing.Require(false, "stop")
}

test "block" {
    defer { testing.Expect(false, "after block") }
    let value := {
        if Add(1, 1) == 2 { testing.Skip("in block") }
        return 1
    }
    testing.Expect(value == 1)
}

test "branches in defer" {
    let flag := Add(1, 1) == 2
    defer {
        if flag { testing.Expect(false, "taken") } else { testing.Expect(false, "not taken") }
        let mut n := 0
        while n < 2 {
            testing.Expect(n == 0, "loop")
            n += 1
        }
    }
}

test "bare return" {
    defer { testing.Expect(false, "after return") }
    if Add(1, 1) == 2 { return }
    testing.Log("never")
}

test "completes" {
    defer { testing.Log("last defer") }
    defer {
        testing.ExpectEqual(1, 2)
        testing.Log("cleanup continued")
        testing.Expect(true)
    }
    testing.Log("body")
}

test "passes" {
    defer { testing.Expect(Add(1, 1) == 3) }
    testing.Pass()
}

test "stays skipped" {
    defer { testing.Log("quiet") }
    testing.Skip("not here")
}

static let mut Calls: int := 0
fn Next() int {
    Calls += 1
    return Calls
}

test "keeps failure" {
    defer {
        testing.ExpectEqual(1, Next())
        testing.Log("fine")
    }
    testing.Expect(false, "early")
}

test "evaluated once" { testing.ExpectEqual(1, Calls) }
`

// TestSecTestRecordsDeferredExpectations runs expectations and logs of defer
// bodies through sec test: a failure recorded during cleanup fails an
// invocation that completed, passed, skipped, returned or left through an
// error, a block or a requirement; a log and a successful expectation change
// no outcome; and a child failing only in its own cleanup fails its parents.
//
// Rules:
//   - rules/tooling/testing.md — §§ 9.5, 21.5(7)-(11), 22.7, 22.8
func TestSecTestRecordsDeferredExpectations(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": deferredRecordTests})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	text := out.String()
	for name, status := range map[string]string{
		"runtime text": "FAIL", "parent": "FAIL", "nested": "FAIL", "owned": "PASS", "owned freed": "PASS", "error boundary": "FAIL",
		"require": "FAIL", "block": "FAIL", "branches in defer": "FAIL", "bare return": "FAIL", "completes": "FAIL", "passes": "FAIL", "stays skipped": "SKIP",
		"keeps failure": "FAIL", "evaluated once": "PASS",
	} {
		if !strings.Contains(text, fmt.Sprintf("%-13s calc %q  ", status, name)) {
			t.Errorf("%q is not %s", name, status)
		}
	}
	for _, want := range []string{
		"expect-failed: sum 3",
		"log: child was true\n    log: child was false\n    log: child was true",
		"    log: body\n    log: cleanup continued\n    log: last defer",
		"PASS          calc \"parent\" / \"child 1\"",
		"FAIL          calc \"nested\" / \"outer child\" / \"inner child\"",
		"unexpected-error: ParseError.Empty",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	// Each failing deferred expectation reports exactly once.
	if count := strings.Count(text, "expect-failed"); count != 12 {
		t.Errorf("%d failed expectations, want 12", count)
	}
	if t.Failed() {
		t.Log(text)
	}
}

const blockTerminationTests = `module calc

test "fails in a block" {
    let value := {
        if Add(1, 1) == 2 {
            testing.Fail("from the block")
        }
        return 1
    }
    testing.Log("never")
    testing.Expect(value == 1)
}

test "requires in a nested block" {
    let value := {
        let inner := {
            testing.Require(Add(1, 1) == 3, "nested")
            return 1
        }
        return inner + 1
    }
    testing.Expect(value == 2)
}

test "skips in a block" {
    let value := {
        if Add(1, 1) == 2 {
            testing.Skip("from the block")
        }
        return 0
    }
    testing.Expect(value == 0)
}

test "completes the block" {
    let value := {
        if Add(1, 1) == 3 {
            testing.Fail("not taken")
        }
        return 5
    }
    testing.Expect(value == 5)
}
`

// TestSecTestTerminatesFromBlockExpressions runs testing terminations inside
// block expression bodies through sec test: Fail, Require (also in a nested
// block) and Skip end the whole test rather than completing their block, and
// a block whose termination is not taken completes with its result.
// Rules: rules/tooling/testing.md — §§ 12-14, 17.1, 21.1; rules/foundations/grammar.md — § 67A.
func TestSecTestTerminatesFromBlockExpressions(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": blockTerminationTests})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	text := out.String()
	for _, want := range []string{
		`FAIL          calc "fails in a block"`,
		"fail: from the block",
		`FAIL          calc "requires in a nested block"`,
		"require-failed: nested",
		`SKIP          calc "skips in a block"`,
		`PASS          calc "completes the block"`,
		"4 selected: 1 passed, 2 failed, 1 skipped",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "log: never") {
		t.Fatalf("Fail completed its block instead of the test:\n%s", text)
	}
}

// TestSecTestOutcomeCombinations runs selections of one module through sec
// test and checks the run status, the summary and the structured result of
// each combination the regression matrix names: all pass, one fail, all
// skipped (still success, with the every-test-skipped note), mixed pass/skip
// and a filter that selects nothing.
// Rules: rules/tooling/testing.md — §§ 29.3, 30.2–30.4, 31, 43.5.
func TestSecTestOutcomeCombinations(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": executedTests})
	for _, tc := range []struct {
		name, pattern string
		status        int
		want          []string
		statuses      []testStatus
	}{
		{"all pass", "^adds$", testExitSuccess, []string{"1 selected: 1 passed, 0 failed, 0 skipped"}, []testStatus{testPassed}},
		{"one fail", "^(adds|fails)$", testExitTestFailure, []string{"2 selected: 1 passed, 1 failed, 0 skipped"}, []testStatus{testPassed, testFailed}},
		{"all skipped", "^skips$", testExitSuccess, []string{"1 selected: 0 passed, 0 failed, 1 skipped", "note: every selected test was skipped; no test passed"}, []testStatus{testSkipped}},
		{"mixed pass/skip", "^(adds|skips)$", testExitSuccess, []string{"2 selected: 1 passed, 0 failed, 1 skipped"}, []testStatus{testPassed, testSkipped}},
		{"zero selected", "^nothing$", testExitSuccess, []string{`no tests match --run "^nothing$" (4 discovered)`, "0 selected: 0 passed"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if status := runTestCommand([]string{"--run", tc.pattern, dir}, &out); status != tc.status {
				t.Fatalf("status = %d, want %d\n%s", status, tc.status, out.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("missing %q in\n%s", want, out.String())
				}
			}
			if tc.name != "all skipped" && strings.Contains(out.String(), "note: every selected test was skipped") {
				t.Fatalf("skip note without an all-skipped run:\n%s", out.String())
			}
			out.Reset()
			if status := runTestCommand([]string{"--json", "--run", tc.pattern, dir}, &out); status != tc.status {
				t.Fatalf("json status = %d, want %d\n%s", status, tc.status, out.String())
			}
			var report testRunReport
			if err := json.Unmarshal(out.Bytes(), &report); err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			statuses := []testStatus{}
			for _, module := range report.Modules {
				for _, test := range module.Tests {
					statuses = append(statuses, test.Status)
				}
			}
			if !equalStatuses(statuses, tc.statuses) || report.Summary.Selected != len(tc.statuses) {
				t.Fatalf("json statuses = %v, want %v (%+v)", statuses, tc.statuses, report.Summary)
			}
		})
	}
}

// TestSecTestArtifactHoldsOnlySelectedCode selects one test of a tests/
// integration module and checks what goes into its artifact: no unselected
// test body, no helper only another test uses, no unused production code, and
// no imported module the selected test does not reach; the selected test
// still links and runs, and selecting the other test keeps its own code
// (testing.md § 28.7).
func TestSecTestArtifactHoldsOnlySelectedCode(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	root := t.TempDir()
	for name, text := range map[string]string{
		".sec/sec.toml":             "[project]\nname='demo'\nuuid='550e8400-e29b-41d4-a716-446655440000'\n[version]\nmajor=1\nminor=0\nrevision=0\nbuild=0\nformat='[major].[minor].[revision]'\n[target.app]\nkind='command'\nsource='cmd/app'\nvariants=['linux']\n[variant.linux]\nos='linux'\narch='amd64'\n",
		"cmd/app/main.sec":          "module main\n\nfn main() int {\n    return 0\n}\n",
		"calc/calc.sec":             "module calc\n\nfn Add(a: int, b: int) int {\n    return a + b\n}\n\nfn Unused() int {\n    return 7\n}\n",
		"tests/helpers/helpers.sec": "module helpers\n\nfn Two() int {\n    return 2\n}\n",
		"tests/calc/calc_test.sec":  "module calc\n\nimport \"calc\"\nimport \"tests/helpers\"\n\nfn OnlyFirst() int {\n    return 1\n}\n\nfn OnlySecond() int {\n    return helpers.Two()\n}\n\ntest \"first\" {\n    testing.Expect(calc.Add(OnlyFirst(), 1) == 2)\n}\n\ntest \"second\" {\n    testing.Expect(OnlySecond() == 2)\n}\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var compiled map[string][]string
	observeTestArtifact = func(modules []*semantic.Module) {
		for _, module := range modules {
			for _, function := range module.Functions {
				compiled[module.Identity] = append(compiled[module.Identity], function.Name)
			}
		}
	}
	defer func() { observeTestArtifact = nil }()
	run := func(pattern string) map[string][]string {
		t.Helper()
		compiled = map[string][]string{}
		var out bytes.Buffer
		if status := runTestCommand([]string{"--run", pattern, filepath.Join(root, "tests", "calc")}, &out); status != testExitSuccess || !strings.Contains(out.String(), "1 selected: 1 passed") {
			t.Fatalf("--run %s = %d\n%s", pattern, status, out.String())
		}
		return compiled
	}
	has := func(names []string, name string) bool { return slices.Contains(names, name) }

	first := run("^first$")
	tests := first["calc"]
	if !has(tests, "test#1") || has(tests, "test#2") || !has(tests, "OnlyFirst") || has(tests, "OnlySecond") {
		t.Fatalf("test module of first = %v", first)
	}
	if _, imported := first["helpers"]; imported {
		t.Fatalf("unreached imported module compiled: %v", first)
	}
	second := run("^second$")
	if tests := second["calc"]; !has(tests, "test#2") || has(tests, "test#1") || !has(tests, "OnlySecond") || has(tests, "OnlyFirst") || !has(second["helpers"], "helpers.Two") {
		t.Fatalf("artifact of second = %v", second)
	}
	for _, names := range [][]string{first["calc"], second["calc"]} {
		if has(names, "Unused") {
			t.Fatalf("unused production code retained: %v", names)
		}
	}
}

func equalStatuses(got, want []testStatus) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

// TestSecTestReportsUnionErrorIdentity runs tests whose unexpected errors are
// payload-carrying union errors: each report names the concrete variant with
// its static error type instead of an opaque identity, and a variant's scalar
// payload is shown with it (ParseError.InvalidHeader(7)).
// Rules: rules/tooling/testing.md — §§ 10.2-10.3, 19.1-19.3, 31.3, 36.1; rules/errors/errorhandling.md — § 41.
func TestSecTestReportsUnionErrorIdentity(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc.sec": calcProduction, "calc_test.sec": `module calc

type ParseError union error {
    InvalidHeader(int)
    Truncated
    Unsupported(int)
}

fn Parse(kind: int) Result[int, ParseError] {
    if kind == 0 {
        return Err(ParseError.InvalidHeader(7))
    }
    if kind == 1 {
        return Err(ParseError.Truncated)
    }
    if kind == 2 {
        return Err(ParseError.Unsupported(-3))
    }
    return Ok(kind)
}

test "header" {
    let value := try Parse(0)
    testing.Expect(value == 0)
}

test "truncated" {
    let value := try Parse(1)
    testing.Expect(value == 0)
}

test "unsupported" {
    let value := try Parse(2)
    testing.Expect(value == 0)
}

test "parses" {
    let value := try Parse(5)
    testing.Expect(value == 5)
}
`})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	for _, want := range []string{
		"calc_test.sec:23:18: unexpected-error: ParseError.InvalidHeader(7)\n",
		"calc_test.sec:28:18: unexpected-error: ParseError.Truncated\n",
		"calc_test.sec:33:18: unexpected-error: ParseError.Unsupported(-3)\n",
		`PASS          calc "parses"`,
		"4 selected: 1 passed, 3 failed",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "error identity") {
		t.Fatalf("opaque identity reported\n%s", out.String())
	}
}

// TestSecTestRunsThePlanInOneHarness runs a project whose plan has a
// white-box test module and a tests/ integration module importing it: both
// link into one harness artifact with plan-wide unique compact TestIds, the
// module tested in the plan is compiled once and also serves the
// integration module's import, and fail-fast spans the modules.
// Rules: rules/tooling/testing.md — §§ 26.3, 27.4, 28.2, 29.2, 32, 36.2.
func TestSecTestRunsThePlanInOneHarness(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	root := t.TempDir()
	for name, text := range map[string]string{
		".sec/sec.toml":              "[project]\nname='demo'\nuuid='550e8400-e29b-41d4-a716-446655440000'\n[version]\nmajor=1\nminor=0\nrevision=0\nbuild=0\nformat='[major].[minor].[revision]'\n[target.app]\nkind='command'\nsource='cmd/app'\nvariants=['linux']\n[variant.linux]\nos='linux'\narch='amd64'\n",
		"cmd/app/main.sec":           "module main\n\nfn main() int {\n    return 0\n}\n",
		"calc/calc.sec":              "module calc\n\nfn Add(a: int, b: int) int {\n    return a + b\n}\n",
		"calc/calc_test.sec":         "module calc\n\ntest \"adds\" {\n    testing.Expect(Add(1, 2) == 3)\n}\n\ntest \"breaks\" {\n    testing.Expect(Add(1, 1) == 3)\n}\n",
		"tests/integ/integ_test.sec": "module integ\n\nimport \"calc\"\n\ntest \"uses calc\" {\n    testing.Expect(calc.Add(2, 2) == 4)\n}\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var artifacts [][]*semantic.Module
	observeTestArtifact = func(modules []*semantic.Module) { artifacts = append(artifacts, modules) }
	defer func() { observeTestArtifact = nil }()

	var out bytes.Buffer
	if status := runTestCommand([]string{root}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	for _, want := range []string{`PASS          calc "adds"`, `FAIL          calc "breaks"`, `PASS          integ "uses calc"`, "3 selected: 2 passed, 1 failed"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in\n%s", want, out.String())
		}
	}
	if len(artifacts) != 1 {
		t.Fatalf("%d test artifacts for one plan, want 1", len(artifacts))
	}
	identities := map[string]int{}
	ids := map[uint32]string{}
	for _, module := range artifacts[0] {
		identities[module.Identity]++
		for _, function := range module.Functions {
			if function.Test == nil {
				continue
			}
			if previous, taken := ids[function.Test.ID]; taken {
				t.Fatalf("TestId %d of %s already belongs to %s", function.Test.ID, function.Test.Name, previous)
			}
			ids[function.Test.ID] = function.Test.Name
		}
	}
	if len(ids) != 3 || identities["calc"] != 1 || identities["integ"] != 1 {
		t.Fatalf("artifact modules %v, TestIds %v", identities, ids)
	}

	// Fail-fast stops the one harness before the other module's test.
	artifacts = nil
	out.Reset()
	if status := runTestCommand([]string{"--json", "--fail-fast", root}, &out); status != testExitTestFailure {
		t.Fatalf("fail-fast status = %d\n%s", status, out.String())
	}
	var report testRunReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	statuses := map[string]testStatus{}
	for _, module := range report.Modules {
		for _, test := range module.Tests {
			statuses[test.Name] = test.Status
		}
	}
	if statuses["adds"] != testPassed || statuses["breaks"] != testFailed || statuses["uses calc"] != testNotRun || len(artifacts) != 1 {
		t.Fatalf("fail-fast statuses = %v (%d artifacts)", statuses, len(artifacts))
	}
}
