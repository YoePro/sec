package sema

import (
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

const payloadViewSource = `
module main

type Pick union { None, One(StringView), Two { L: StringView, R: StringView } }

fn Narrow(v: Option[StringView], w: StringView) Option[StringView] {
    match v {
        None => { return Some(w) }
        Some(p) => { return Some(p[0..<1]) }
    }
}
fn Whole(v: Option[StringView], w: StringView) Option[StringView] {
    if w.Len == 9 { return v }
    return Some(w[0..<1])
}
fn Either(v: Pick, w: StringView) StringView {
    match v {
        One(p) => { return p[0..<1] }
        Two(both) => { return both.R[0..<1] }
        None => { return w }
    }
}
fn Slice(v: Option[ref int[]]) Option[ref int[]] {
    match v {
        None => { return None() }
        Some(p) => { return Some(ref p[0..<1]) }
    }
}
`

// A range or a reborrow of a reference taken out of a parameter's payload
// names the storage of the caller, not the binding, and a holder that starts
// empty lends nothing to the value computed from it.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 5.5, 12–14
//   - rules/memory/lifetime_analysis.md — §§ 14, 28
func TestPayloadViewsKeepTheCallersStorage(t *testing.T) {
	input := payloadViewSource + `
fn Fold(text: string) uint {
    let mut common: Option[StringView] := None()
    let mut index: uint := 0
    while index < 3 {
        common = Narrow(common, text[0..<1])
        common = Whole(common, text[0..<1])
        index += 1
    }
    common = Whole(common, text[..])
    match common {
        Some(p) => { return p.Len }
        None => { return 0 }
    }
}
`
	if errors := analyzeSourceRaw(t, input); len(errors) != 0 {
		t.Fatalf("errors = %v", errors)
	}
}

// The value computed from a payload still borrows everything it may refer to,
// also when its holder is empty on only some of the paths.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 5.5, 12–14
//   - rules/memory/lifetime_analysis.md — §§ 14, 28
func TestPayloadViewsStillBorrowTheirSource(t *testing.T) {
	for _, test := range []struct{ name, body, id string }{
		{"payload range", `let mut t := "abc" let u := "q" let d := Narrow(Some(t[..]), u[..]) t = "x" return Size(d)`, diagnostics.BorrowMutationConflict},
		{"whole parameter", `let mut t := "abc" let u := "q" let c: Option[StringView] := Some(t[..]) let d := Whole(c, u[..]) t = "x" return Size(d)`, diagnostics.BorrowMutationConflict},
		{"named variant", `let mut t := "abc" let u := "q" let d := Either(Pick.One(t[..]), u[..]) t = "x" return d.Len`, diagnostics.BorrowMutationConflict},
		{"empty on one path", `let mut t := "abc" let u := "q" let mut c: Option[StringView] := None() if u.Len == 1 { c = Some(t[..]) } let d := Narrow(c, u[..]) t = "x" return Size(d)`, diagnostics.BorrowMutationConflict},
		{"filled by the loop", `let mut t := "abc" let u := "q" let mut c: Option[StringView] := None() let mut d := Narrow(c, u[..]) let mut i := 0 while i < 3 { d = Narrow(c, u[..]) c = Some(t[..]) i += 1 } t = "x" return Size(d)`, diagnostics.BorrowMutationConflict},
		{"copied empty holder", `let mut t := "abc" let mut c: Option[StringView] := None() let e := c c = Narrow(e, t[..]) t = "x" return Size(c)`, diagnostics.BorrowMutationConflict},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := payloadViewSource + "fn Size(v: Option[StringView]) uint { match v { Some(p) => { return p.Len } None => { return 0 } } }\nfn Use() uint { " + test.body + " }\n"
			errors := analyzeSourceRaw(t, input)
			if len(errors) != 1 || errors[0].ID != test.id || !strings.Contains(errors[0].Message, "cannot assign to t") {
				t.Fatalf("errors = %v", errors)
			}
		})
	}
	local := payloadViewSource + `
fn Leak() Option[StringView] {
    let t := "abc"
    let mut c: Option[StringView] := None()
    let mut i := 0
    while i < 3 {
        c = Narrow(c, t[0..<1])
        i += 1
    }
    return c
}
fn LeakArray(d: int[2]) Option[ref int[]] {
    let v: Option[ref int[]] := Some(ref d[..])
    return Slice(v)
}
`
	errors := analyzeSourceRaw(t, local)
	if len(errors) != 2 || errors[0].ID != diagnostics.EscapeLocalStorage || errors[1].ID != diagnostics.EscapeLocalStorage {
		t.Fatalf("errors = %v", errors)
	}
}

// A loop that hands its holder back to the same call settles: the holder may be
// empty before the first iteration, and a range taken of the previous range
// lies within it. The binding then still names what it borrows.
//
// Rules:
//   - rules/memory/lifetime_analysis.md — §§ 11.3, 14, 28
//   - rules/memory/borrowing.md — § 14.3
func TestLoopCarriedViewsSettle(t *testing.T) {
	const source = payloadViewSource + `
fn Shared(v: Option[StringView], line: StringView, n: uint) Option[StringView] {
    if n == line.Len { return v }
    let head := line[0..<n]
    match v {
        None => { return Some(head) }
        Some(p) => { return Some(p[0..<n]) }
    }
}
fn Skip(v: StringView, n: uint) StringView { return v[n..<v.Len] }
fn Prefix(text: string) uint {
    let mut common: Option[StringView] := None()
    let mut index: uint := 0
    while index < text.Len {
        common = Shared(common, text[index..<text.Len], index)
        index += 1
    }
    let found := match common { None => { return 0 } Some(p) => p }
    return found.Len
}
fn Rest(text: string) uint {
    let mut rest: StringView := text[0..<text.Len]
    while rest.Len > 1 { rest = Skip(rest, 1) }
    return rest.Len
}
`
	analyzer := NewAnalyzer()
	program := parseTestingRunProgram(t, source)
	if errors := analyzer.Analyze(program); len(errors) != 0 {
		t.Fatalf("errors = %v", errors)
	}
	reads := map[string]bool{}
	walkASTValue(reflect.ValueOf(program), func(node any) {
		identifier, named := node.(*ast.Identifier)
		if !named {
			return
		}
		facts, known := analyzer.ResolvedHolderReadOf(identifier)
		if known && len(facts.OriginPlaces) != 0 && facts.OriginPlaces[0].Root == "text" {
			reads[identifier.Value] = true
		}
	})
	if !reads["p"] || !reads["rest"] {
		t.Fatalf("holder reads that name text = %v", reads)
	}

	conflict := payloadViewSource + `
fn Skip(v: StringView, n: uint) StringView { return v[n..<v.Len] }
fn Use() uint {
    let mut text := "abcd"
    let mut rest: StringView := text[0..<4]
    while rest.Len > 1 { rest = Skip(rest, 1) }
    text = "x"
    return rest.Len
}
`
	errors := analyzeSourceRaw(t, conflict)
	if len(errors) != 1 || errors[0].ID != diagnostics.BorrowMutationConflict {
		t.Fatalf("errors = %v", errors)
	}
}
