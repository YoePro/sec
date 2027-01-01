package sema

import (
	"strings"
	"testing"
)

const lambdaCaptureArgumentPrelude = `module main

@noCopy
type Change mut fn() int

type Holder struct {
    f: Change,
}

type Reader struct {
    f: fn() int,
}

fn Apply(-> f: Change, v: int) int {
    let mut own :<- f
    return own() + v
}

fn Read(v: int, f: fn() int) int {
    return f() + v
}

fn Bump(r: ref mut int, f: fn() int) int { discard r
    return f()
}

fn Call(-> f: Change) int {
    let mut own :<- f
    return own()
}

`

func lambdaCaptureErrors(t *testing.T, body string) []string {
	t.Helper()
	var messages []string
	for _, err := range analyzeSourceRaw(t, lambdaCaptureArgumentPrelude+body+"\nfn main() int {\n    return 0\n}\n") {
		messages = append(messages, err.Message)
	}
	return messages
}

// A closure passed directly as an argument holds its `ref`/`ref mut` capture
// borrows for the whole call: a later argument cannot read storage it holds
// mutably or borrow mutably what it holds shared. A closure stored into a
// field of a local owner makes that owner the holder of its borrows, and one
// stored through a reference parameter is rejected as an escape of local
// storage.
// Rules: rules/memory/borrowing.md — § 15.4; rules/declarations/lambda-functions.md — §§ 20, 23-24.
func TestLambdaCaptureBorrowsBeyondConstruction(t *testing.T) {
	for name, test := range map[string]struct{ body, want string }{
		"later argument reads mutable capture": {"fn F() int {\n    let mut x := 1\n    return Apply(Change(capture(ref mut x) fn() int { *x += 1\n return *x }), x)\n}\n",
			"argument 2 reads x while mutable borrow prepared for argument 1 remains active"},
		"later capture conflicts with mutable argument": {"fn F() int {\n    let mut x := 1\n    return Bump(ref mut x, capture(ref x) fn() int { return *x })\n}\n",
			"argument 2 captures x while mutable borrow prepared for argument 1 remains active"},
		"field of local owner": {"fn F() int {\n    let mut x := 1\n    let mut y := 2\n    let mut h := Holder { f: Change(capture(ref mut y) fn() int { *y += 1\n return *y }) }\n    h.f = Change(capture(ref mut x) fn() int { *x += 1\n return *x })\n    x = 5\n    discard h\n    return x\n}\n",
			"cannot assign to x while it is mutably borrowed"},
		"field through reference parameter": {"fn F(h: ref mut Holder) int {\n    let mut x := 1\n    h.f = Change(capture(ref mut x) fn() int { *x += 1\n return *x })\n    return 0\n}\n",
			"cannot store reference to local variable x into h"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := lambdaCaptureErrors(t, test.body)
			if len(errors) == 0 || !strings.Contains(strings.Join(errors, "\n"), test.want) {
				t.Fatalf("want %q, got %v", test.want, errors)
			}
		})
	}
}

// Reading before the borrowing closure argument, sharing a shared capture,
// a call whose closure argument does not outlive it and a non-borrowing
// closure stay valid.
// Rules: rules/memory/borrowing.md — § 15.4; rules/declarations/lambda-functions.md — §§ 20, 23.
func TestLambdaCaptureBorrowsAccepted(t *testing.T) {
	for name, body := range map[string]string{
		"read before capture":   "fn F() int {\n    let x := 1\n    return Read(x, capture(ref x) fn() int { return *x })\n}\n",
		"call then later write": "fn F() int {\n    let mut x := 1\n    let r := Call(Change(capture(ref mut x) fn() int { *x += 1\n return *x }))\n    x = 3\n    return r + x\n}\n",
		"copy capture argument": "fn F() int {\n    let mut x := 1\n    return Apply(Change(capture(x) fn() int { return x }), x)\n}\n",
		"local field then end":  "fn F() int {\n    let mut x := 1\n    let mut y := 2\n    let mut h := Reader { f: capture(ref y) fn() int { return *y } }\n    h.f = capture(ref x) fn() int { return *x }\n    let total := x + y\n    discard h\n    return total\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if errors := lambdaCaptureErrors(t, body); len(errors) != 0 {
				t.Fatalf("rejected: %v", errors)
			}
		})
	}
}
