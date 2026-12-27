package sema

import (
	"strings"
	"testing"
)

// overlapPrelude declares the ranges' bounds sources and the callables whose
// results or effects the cases borrow through.
const overlapPrelude = `module main
static let mut Bound: uint := 4
fn LowerBound() void { Bound = 0 }
fn Two(a: ref mut int[], b: ref mut int[]) void { a[0] = 1
    b[0] = 2 }
fn Zero(p: ref mut uint) void { *p = 0 }
type Cut struct { n: uint }
impl Cut { fn Low() void { self.n = 0 } }
type Pair struct { left: int, right: int }
fn Left(p: ref mut Pair) ref mut int { return ref mut p.left }
fn Whole[T](v: ref mut T) ref mut T { return v }
fn Down(v: ref mut int, n: int) ref mut int { if n <= 0 { return v }
    return Down(v, n - 1) }
fn Even(v: ref mut int, n: int) ref mut int { if n <= 0 { return v }
    return Odd(v, n - 1) }
fn Odd(v: ref mut int, n: int) ref mut int { if n <= 0 { return v }
    return Even(v, n - 1) }
`

// overlapCodes analyzes one function body and returns its error codes.
func overlapCodes(t *testing.T, signature, body string) []string {
	t.Helper()
	_, errors := analyzeSourceWithAnalyzerRaw(t, overlapPrelude+"fn Case("+signature+") void {\n    "+body+" }\n")
	codes := []string{}
	for _, failure := range errors {
		codes = append(codes, failure.ID+" "+failure.Message)
	}
	return codes
}

// TestSymbolicRangeOverlap borrows two ranges whose bounds are names. They are
// disjoint only when the same unchanged value separates them.
// Rules: rules/memory/borrowing.md — §§ 14.3(4), 36(8).
func TestSymbolicRangeOverlap(t *testing.T) {
	const use = "\n    a[0] = 1\n    b[0] = 2"
	for _, test := range []struct {
		name, signature, body string
		disjoint              bool
	}{
		{"split at one name", "xs: ref mut int[], mid: uint", "let a := ref mut xs[..<mid]\n    let b := ref mut xs[mid..]" + use, true},
		{"arguments split at one name", "xs: ref mut int[], mid: uint", "Two(ref mut xs[..<mid], ref mut xs[mid..])", true},
		{"split at a loop value", "xs: ref mut int[]", "for i in 0..4 { let a := ref mut xs[..<i]\n    let b := ref mut xs[i..]" + use + " }", true},
		{"unrelated names", "xs: ref mut int[], low: uint, high: uint", "let a := ref mut xs[..<low]\n    let b := ref mut xs[high..]" + use, false},
		{"same range", "xs: ref mut int[], mid: uint", "let a := ref mut xs[..<mid]\n    let b := ref mut xs[..<mid]" + use, false},
		{"inclusive end", "xs: ref mut int[], mid: uint", "let a := ref mut xs[..mid]\n    let b := ref mut xs[mid..]" + use, false},
		{"assigned bound", "xs: ref mut int[], start: uint", "let mut mid := start\n    let a := ref mut xs[..<mid]\n    mid = 0\n    let b := ref mut xs[mid..]" + use, false},
		{"bound written by reference", "xs: ref mut int[], start: uint", "let mut mid := start\n    let a := ref mut xs[..<mid]\n    Zero(ref mut mid)\n    let b := ref mut xs[mid..]" + use, false},
		{"bound behind a reference", "xs: ref mut int[], mid: ref mut uint", "let a := ref mut xs[..<*mid]\n    *mid = 0\n    let b := ref mut xs[*mid..]" + use, false},
		{"bound in a field", "xs: ref mut int[], start: uint", "let mut cut := Cut { n: start }\n    let a := ref mut xs[..<cut.n]\n    cut.Low()\n    let b := ref mut xs[cut.n..]" + use, false},
		{"static bound changed by a call", "xs: ref mut int[]", "let a := ref mut xs[..<Bound]\n    LowerBound()\n    let b := ref mut xs[Bound..]" + use, false},
		{"static bound at its first value", "xs: ref mut int[]", "let a := ref mut xs[..<4]\n    let b := ref mut xs[Bound..]" + use, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			codes := overlapCodes(t, test.signature, test.body)
			if test.disjoint && len(codes) != 0 {
				t.Fatalf("disjoint ranges rejected: %v", codes)
			}
			if !test.disjoint && (len(codes) != 1 || !strings.HasPrefix(codes[0], "S1160")) {
				t.Fatalf("diagnostics = %v, want one S1160", codes)
			}
		})
	}
}

// TestCallResultKeepsSourceBorrowed keeps a returned reference while its source
// is used again. Every kind of callee must keep the source borrowed: a summary
// that reaches no fixed point, or none at all, may not free it.
// Rules: rules/memory/borrowing.md — §§ 15, 36; rules/memory/lifetime_analysis.md.
func TestCallResultKeepsSourceBorrowed(t *testing.T) {
	for name, call := range map[string]string{
		"direct":           "Left(ref mut pair)",
		"generic":          "Whole(ref mut value)",
		"generic explicit": "Whole[int](ref mut value)",
		"recursive":        "Down(ref mut value, 3)",
		"mutual recursion": "Even(ref mut value, 3)",
		"function value":   "pick(ref mut value, 3)",
	} {
		t.Run(name, func(t *testing.T) {
			prefix := "let mut value := 1\n    "
			write := "value = 2"
			if name == "direct" {
				prefix, write = "let mut pair := Pair { left: 1, right: 2 }\n    ", "pair.left = 2"
			}
			if name == "function value" {
				prefix += "let pick := Down\n    "
			}
			if codes := overlapCodes(t, "", prefix+"let held := "+call+"\n    *held = 3\n    "+write); len(codes) != 0 {
				t.Fatalf("write after the last use rejected: %v", codes)
			}
			codes := overlapCodes(t, "", prefix+"let held := "+call+"\n    "+write+"\n    *held = 3")
			if len(codes) != 1 || !strings.Contains(codes[0], "borrowed") {
				t.Fatalf("diagnostics = %v, want the write rejected while borrowed", codes)
			}
		})
	}
}
