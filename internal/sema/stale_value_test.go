package sema

import (
	"sort"
	"strings"
	"testing"

	"sec/internal/ast"
)

// indexCheckKinds returns the check chosen for every fixed-array index of a
// source, in source order.
func indexCheckKinds(t *testing.T, source string) []ArrayIndexCheckKind {
	t.Helper()
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, source)
	if len(errors) != 0 {
		t.Fatalf("unexpected errors: %v", errors)
	}
	type located struct {
		line, column int
		kind         ArrayIndexCheckKind
	}
	var found []located
	for expr, plan := range analyzer.resolvedArrayIndexPlans {
		token := expressionToken(ast.Expression(expr))
		found = append(found, located{token.Line, token.Column, plan.CheckKind})
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].line != found[j].line {
			return found[i].line < found[j].line
		}
		return found[i].column < found[j].column
	})
	kinds := make([]ArrayIndexCheckKind, len(found))
	for i := range found {
		kinds[i] = found[i].kind
	}
	return kinds
}

const staleValuePrelude = `module main
static let mut Shared: uint := 1
fn SetShared(value: uint) void { Shared = value }
fn SetTrue(value: uint) bool { Shared = value
    return true }
type Box struct { n: uint }
impl Box { fn Put(value: uint) void { self.n = value } }
fn Bump(p: ref mut uint) void { *p = 7 }
fn BumpBox(p: ref mut Box) void { p.n = 7 }
fn Same(value: int) int { return value }
`

// TestWrittenValueIsNoIndexProof writes an index through every path that is no
// direct assignment. A value or comparison from before the write must not
// remove the bounds check after it.
// Rules: rules/errors/panic.md — § 15.8(1); rules/memory/borrowing.md —
// § 15.2(3); rules/control-flow/flowcontrol_while.md — §§ 28-29.
func TestWrittenValueIsNoIndexProof(t *testing.T) {
	for name, body := range map[string]string{
		"explicit reference":  "let mut i := 1u\n    Bump(ref mut i)\n    return xs[i]",
		"guard then borrow":   "let mut i := 1u\n    if i < 3 { Bump(ref mut i)\n        return xs[i] }\n    return 0",
		"named reference":     "let mut i := 1u\n    let r := ref mut i\n    *r = 7\n    return xs[i]",
		"static value":        "SetShared(7)\n    return xs[Shared]",
		"static at entry":     "return xs[Shared]",
		"static after guard":  "if Shared < 3 { SetShared(7)\n        return xs[Shared] }\n    return 0",
		"static in condition": "if Shared < 3 && SetTrue(7) { return xs[Shared] }\n    return 0",
		"field by method":     "let mut b := Box { n: 1 }\n    if b.n < 3 { b.Put(7)\n        return xs[b.n] }\n    return 0",
		"field by reference":  "let mut b := Box { n: 1 }\n    if b.n < 3 { BumpBox(ref mut b)\n        return xs[b.n] }\n    return 0",
		"static local":        "static let mut n: uint := 1\n    n = n + 3\n    return xs[n]",
		"loop condition":      "let mut i := 1u\n    while xs[i] < 10 { i = 7 }\n    return 0",
		"guarded loop":        "let mut i := start\n    if i < 3 { while xs[i] < 10 { i = 7 } }\n    return 0",
		"loop borrow":         "let mut i := 1u\n    let mut sum := 0\n    for k in 0..<2 { sum += xs[i] + k\n        Bump(ref mut i) }\n    return sum",
		"deferred read":       "let mut i := 1u\n    defer { discard Same(xs[i]) }\n    i = 7\n    return 0",
	} {
		t.Run(name, func(t *testing.T) {
			source := staleValuePrelude + "fn Read(start: uint) int { let xs := [5, 6, 7]\n    " + body + " }\n"
			if !strings.Contains(body, "start") {
				source = strings.Replace(source, "Read(start: uint)", "Read()", 1)
			}
			kinds := indexCheckKinds(t, source)
			if len(kinds) != 1 || kinds[0] != ArrayIndexRuntimeCheck {
				t.Fatalf("index checks = %v, want one run-time check", kinds)
			}
		})
	}
}

// TestUnwrittenValueKeepsIndexProof keeps the proofs that still hold: a call
// that cannot reach the binding, an assignment the path follows and the length
// of an array the body owns.
// Rules: rules/errors/panic.md — § 15.8(1); rules/errors/runtime_checks.md —
// static proof and check elimination.
func TestUnwrittenValueKeepsIndexProof(t *testing.T) {
	for name, body := range map[string]string{
		"private value":      "let mut i := 1u\n    discard Same(4)\n    return xs[i]",
		"direct assignment":  "let mut i := 7u\n    i = 2\n    return xs[i]",
		"guard over a call":  "if start < 3 { discard Same(4)\n        return xs[start] }\n    return 0",
		"length over a call": "if start < xs.Len { discard Same(4)\n        return xs[start] }\n    return 0",
		"guarded condition":  "let mut i := start\n    while i < 3 && xs[i] < 10 { i += 1 }\n    return 0",
	} {
		t.Run(name, func(t *testing.T) {
			source := staleValuePrelude + "fn Read(start: uint) int { let xs := [5, 6, 7]\n    " + body + " }\n"
			if !strings.Contains(body, "start") {
				source = strings.Replace(source, "Read(start: uint)", "Read()", 1)
			}
			kinds := indexCheckKinds(t, source)
			if len(kinds) != 1 || kinds[0] != ArrayIndexProvenSafe {
				t.Fatalf("index checks = %v, want one proof", kinds)
			}
		})
	}
}
