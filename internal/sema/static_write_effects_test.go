package sema

import (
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
