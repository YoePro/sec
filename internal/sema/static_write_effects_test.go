package sema

import (
	"os"
	"strings"
	"testing"
)

const staticWritePrelude = `module main

type Box struct {
    value: int,
}

type Number union {
    Value(int),
    Empty,
}

static let mut Counter: Box := Box { value: 0 }
static let mut Other: Box := Box { value: 0 }
static let mut State: Number := Number.Value(1)

fn Reset() void {
    Counter.value = 0
}

fn ResetLater() void {
    Reset()
}

fn ResetState() void {
    State = Number.Empty
}

fn Borrow() int {
    let r := ref mut Counter
    r.value = 2
    return r.value
}

fn Touch() void {
    Other.value = 1
}

fn Peek() int {
    return Counter.value
}

fn Local() void {
    static let mut Calls: int := 0
    Calls = 1
}

fn Countdown(n: int) void {
    if n > 0 {
        Countdown(n - 1)
        return
    }
    Counter.value = 0
}

type Service struct {
    id: int,
}

impl Service {
    fn Clear() void {
        Counter.value = 0
    }
}

`

func staticWriteErrors(t *testing.T, body string) []string {
	t.Helper()
	var messages []string
	for _, err := range analyzeSourceRaw(t, staticWritePrelude+body+"\nfn main() int {\n    return 0\n}\n") {
		messages = append(messages, err.Message)
	}
	return messages
}

// static.md § 17, borrowing.md §§ 6, 15: a call to a known function that may
// write or mutably borrow a mutable static, directly or through its own
// callees (including recursion, methods and callees declared later), is
// checked against the caller's
// live borrows of that static exactly like a direct write.
func TestCalleeStaticWritesConflictWithLiveBorrows(t *testing.T) {
	for name, test := range map[string]struct{ body, want string }{
		"direct callee":         {"fn F() int {\n    let r := ref Counter\n    Reset()\n    return r.value\n}\n", "cannot call Reset, which may write Counter while it is shared borrowed"},
		"match payload":         {"fn F() int {\n    match State {\n        Value(ref n) => {\n            ResetState()\n            return *n\n        }\n        Empty => {\n            return 0\n        }\n    }\n}\n", "cannot call ResetState, which may write State while it is shared borrowed"},
		"transitive callee":     {"fn F() int {\n    let r := ref Counter\n    ResetLater()\n    return r.value\n}\n", "cannot call ResetLater, which may write Counter"},
		"mutable borrow":        {"fn F() int {\n    let r := ref Counter\n    discard Borrow()\n    return r.value\n}\n", "cannot call Borrow, which may write Counter"},
		"recursive callee":      {"fn F() int {\n    let r := ref Counter\n    Countdown(3)\n    return r.value\n}\n", "cannot call Countdown, which may write Counter"},
		"method callee":         {"fn F(s: ref Service) int {\n    let r := ref Counter\n    s.Clear()\n    return r.value\n}\n", "which may write Counter"},
		"callee declared later": {"fn F() int {\n    let r := ref Counter\n    Later()\n    return r.value\n}\n\nfn Later() void {\n    Counter.value = 9\n}\n", "cannot call Later, which may write Counter"},
		"mutual recursion":      {"fn F() int {\n    let r := ref Counter\n    Ping(2)\n    return r.value\n}\n\nfn Ping(n: int) void {\n    if n > 0 {\n        Pong(n - 1)\n    }\n}\n\nfn Pong(n: int) void {\n    if n == 0 {\n        Counter.value = 0\n        return\n    }\n    Ping(n - 1)\n}\n", "cannot call Ping, which may write Counter"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := staticWriteErrors(t, test.body)
			if len(errors) != 1 || !strings.Contains(errors[0], test.want) {
				t.Fatalf("want %q, got %v", test.want, errors)
			}
		})
	}
}

// Calls that write another static, only read the borrowed one, write a
// function-local static (invisible to the caller), or run after the borrow
// ended stay valid.
func TestCalleeStaticWritesAccepted(t *testing.T) {
	for name, body := range map[string]string{
		"other static":       "fn F() int {\n    let r := ref Counter\n    Touch()\n    return r.value\n}\n",
		"reading callee":     "fn F() int {\n    let r := ref Counter\n    let v := Peek()\n    return r.value + v\n}\n",
		"local static":       "fn F() int {\n    let r := ref Counter\n    Local()\n    return r.value\n}\n",
		"after last use":     "fn F() int {\n    let r := ref Counter\n    let v := r.value\n    Reset()\n    return v\n}\n",
		"direct write still": "fn F() void {\n    Reset()\n    Counter.value = 3\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if errors := staticWriteErrors(t, body); len(errors) != 0 {
				t.Fatalf("rejected: %v", errors)
			}
		})
	}
}

const staticCallPrelude = `interface Runner {
    fn Go() void
}

type Quiet struct {
    id: int,
}

impl Quiet implements Runner {
    fn Go() void {}
}

fn Nothing() void {}

extern "C" fn poke() void

fn Poke() void {
    unsafe {
        poke()
    }
}

type Pair struct {
    left: int,
    right: int,
}

static let mut Both: Pair := Pair { left: 0, right: 0 }

fn SetRight() void {
    Both.right = 1
}

type Meter struct {
    id: int,
}

impl Meter {
    property Level: int {
        get {
            Counter.value = 4
            return 1
        }
    }
}

fn Apply[T](value: T) void {
    Counter.value = 5
}

fn Start[T: Runner](value: ref T) void {
    value.Go()
}

`

// borrowing.md § 28(8)-(11): indirect calls contribute the union of a closed
// target set, and open, foreign and constraint calls may write every mutable
// static, also when they are reached through a known callee.
func TestIndirectStaticWritesConflictWithLiveBorrows(t *testing.T) {
	const loan = "    let r := ref Counter\n"
	const use = "    return r.value\n}\n"
	const any = "while Counter is shared borrowed: the call may write any mutable static"
	for name, test := range map[string]struct{ body, want string }{
		"function value parameter": {"fn F(callback: fn() void) int {\n" + loan + "    callback()\n" + use, "cannot call callback " + any},
		"closed set of one":        {"fn F() int {\n    let run := Reset\n" + loan + "    run()\n" + use, "cannot call run, which may write Counter"},
		"closed union":             {"fn F(which: bool) int {\n    let mut run := Nothing\n    if which {\n        run = Reset\n    }\n" + loan + "    run()\n" + use, "cannot call run, which may write Counter"},
		"lambda when called":       {"fn F() int {\n    let run := fn() void {\n        Counter.value = 3\n    }\n" + loan + "    run()\n" + use, "cannot call run, which may write Counter"},
		"interface":                {"fn F(runner: ref Runner) int {\n" + loan + "    runner.Go()\n" + use, any},
		"foreign":                  {"fn F() int {\n" + loan + "    unsafe {\n        poke()\n    }\n" + use, any},
		"nested foreign":           {"fn F() int {\n" + loan + "    Poke()\n" + use, "cannot call Poke " + any},
		"nested callback":          {"fn Each(callback: fn() void) void {\n    callback()\n}\n\nfn F() int {\n" + loan + "    Each(Nothing)\n" + use, "cannot call Each " + any},
		"constraint":               {"fn F[T: Runner](value: ref T) int {\n" + loan + "    value.Go()\n" + use, any},
		"generic callee":           {"fn F() int {\n" + loan + "    Apply(1)\n" + use, "which may write Counter"},
		"property":                 {"fn F(meter: ref Meter) int {\n" + loan + "    let level := meter.Level\n    return r.value + level\n}\n", "which may write Counter"},
		"same field":               {"fn F() int {\n    let r := ref Both.right\n    SetRight()\n    return *r\n}\n", "cannot call SetRight, which may write Both"},
		"local static reentered":   {"fn F(callback: fn() void) int {\n    static let mut calls: Box := Box { value: 0 }\n    let r := ref calls\n    callback()\n" + use, "cannot call callback while calls is shared borrowed"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := staticWriteErrors(t, staticCallPrelude+test.body)
			if len(errors) != 1 || !strings.Contains(errors[0], test.want) {
				t.Fatalf("want %q, got %v", test.want, errors)
			}
		})
	}
}

// Calls whose every target is known not to write the borrowed Place, closures
// that are only built, and calls after the borrow ended stay valid.
func TestIndirectStaticWritesAccepted(t *testing.T) {
	const loan = "    let r := ref Counter\n"
	const use = "    return r.value\n}\n"
	for name, body := range map[string]string{
		"closed set":           "fn F(which: bool) int {\n    let mut run := Nothing\n    if which {\n        run = Touch\n    }\n" + loan + "    run()\n" + use,
		"closure construction": "fn F() int {\n" + loan + "    let run := fn() void {\n        Counter.value = 3\n    }\n    let v := r.value\n    run()\n    return v\n}\n",
		"open after last use":  "fn F(callback: fn() void) int {\n" + loan + "    let v := r.value\n    callback()\n    return v\n}\n",
		"foreign after use":    "fn F() int {\n" + loan + "    let v := r.value\n    Poke()\n    return v\n}\n",
		"other field":          "fn F() int {\n    let r := ref Both.left\n    SetRight()\n    return *r\n}\n",
		"concrete constraint":  "fn F(quiet: ref Quiet) int {\n" + loan + "    Start(quiet)\n" + use,
		"immutable static":     "static let Fixed: Box := Box { value: 0 }\n\nfn F(callback: fn() void) int {\n    let r := ref Fixed\n    callback()\n" + use,
		"local borrow":         "fn F(callback: fn() void) int {\n    let box := Box { value: 0 }\n    let r := ref box\n    callback()\n" + use,
	} {
		t.Run(name, func(t *testing.T) {
			if errors := staticWriteErrors(t, staticCallPrelude+body); len(errors) != 0 {
				t.Fatalf("rejected: %v", errors)
			}
		})
	}
}

// diagnostics.md § 9: the conflict names the borrow, the holder's later use
// and the code that may write the static.
func TestStaticWriteConflictEvidence(t *testing.T) {
	for name, test := range map[string]struct{ call, want string }{
		"write":   {"ResetLater()", "the call may write Counter.value here"},
		"foreign": {"Poke()", "the foreign function poke may call back into code that writes it"},
	} {
		t.Run(name, func(t *testing.T) {
			source := staticWritePrelude + staticCallPrelude + "fn F() int {\n    let r := ref Counter\n    " + test.call + "\n    return r.value\n}\n\nfn main() int {\n    return 0\n}\n"
			errors := analyzeSourceRaw(t, source)
			if len(errors) != 1 || errors[0].PreviousLine == 0 {
				t.Fatalf("got %v", errors)
			}
			labels := map[string]bool{}
			for _, related := range errors[0].Related {
				labels[related.Label] = true
			}
			if !labels[test.want] || !labels["borrow holder r keeps authority live"] {
				t.Fatalf("missing evidence %q in %v", test.want, labels)
			}
		})
	}
}

// borrowing.md § 28(7)-(11): each marked line of the fixture is rejected and
// nothing else is; the valid fixture is accepted.
func TestStaticWriteCallFixtures(t *testing.T) {
	for _, name := range []string{"valid", "invalid"} {
		source, err := os.ReadFile("../../testdata/sema/static_write_calls_" + name + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		want := map[int]string{}
		for index, line := range strings.Split(string(source), "\n") {
			if _, message, marked := strings.Cut(line, "// error: "); marked {
				want[index+1] = message
			}
		}
		if (name == "invalid") != (len(want) != 0) {
			t.Fatalf("%s: %d marked lines", name, len(want))
		}
		for _, err := range analyzeSourceRaw(t, string(source)) {
			if message, marked := want[err.Line]; !marked || !strings.Contains(err.Message, message) {
				t.Errorf("%s:%d: unexpected %q", name, err.Line, err.Message)
			}
			delete(want, err.Line)
		}
		for line, message := range want {
			t.Errorf("%s:%d: missing %q", name, line, message)
		}
	}
}
