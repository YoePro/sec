package sema

import "testing"

// Destructuring borrows each named payload field of the proven variant as its
// own place: disjoint fields may be borrowed together, and the union stays
// borrowed for as long as one of them is used.
//
// Rules:
//   - rules/declarations/unions.md — §§ 8, 13
//   - rules/memory/borrowing.md — §§ 8, 14, 18
func TestVariantPayloadFieldBorrows(t *testing.T) {
	const prelude = `
type Figure union {
    Box { W: int, H: int, Name: string },
    Dot,
}

type Kept struct {
    At: ref int,
}

fn Two(a: ref mut int, b: ref mut int) void {
    *a += *b
}
fn Grow(s: ref mut Figure) void {
    match s {
        Box { W: ref mut w, H: ref h } => {
            *w += *h
        }
        Dot => {
        }
    }
}
`
	arm := func(pattern, body string) string {
		return fnBody("s0: Figure", `    let mut s := s0
    match s {
        Box { `+pattern+` } => {
            `+body+`
        }
        Dot => {
        }
    }`)
	}
	checkConformance(t, prelude, []conformanceCase{
		{"two shared", arm("W: ref w, H: ref h", "discard *w + *h"), ""},
		{"mutable and shared", arm("W: ref mut w, H: ref h", "*w += *h"), ""},
		{"two mutable", arm("W: ref mut w, H: ref mut h", "Two(w, h)"), ""},
		{"three fields", arm("W: ref mut w, H: ref mut h, Name: ref n", "discard n.Len\n            *h = *w"), ""},
		{"borrow beside a copy", arm("W: ref mut w, H: h", "*w = h"), ""},
		{"through a mutable reference", fnBody("s: ref mut Figure", "    Grow(s)"), ""},
		{"mutable through a shared reference", fnBody("s: ref Figure", `    match s {
        Box { W: ref mut w } => {
            *w = 1
        }
        Dot => {
        }
    }`), "mutable"},
		{"same field twice", arm("W: ref mut w, W: ref v", "*w = *v"), "bound more than once"},
		{"replaced while borrowed", arm("W: ref mut w, H: ref h", "s = Figure.Dot\n            *w = *h"), "borrowed"},
		{"replaced after the last use", arm("W: ref mut w, H: ref h", "*w = *h\n            s = Figure.Dot"), ""},
		{"borrowed again while in use", arm("W: ref mut w, H: ref h", "Grow(ref mut s)\n            *w = *h"), "borrowed"},
		{"a false guard ends its borrows", fnBody("s0: Figure", `    let mut s := s0
    match s {
        Box { W: ref w, H: ref h } where *w > *h => {
        }
        Box { W: ref mut w, H: ref mut h } where *h > 1 => {
            Two(w, h)
        }
        Box { W: ref mut w } => {
            *w = 1
        }
        Dot => {
        }
    }`), ""},
		{"kept in an outer holder", fnBody("s0: Figure, other: int", `    let s := s0
    let mut held := ref other
    match s {
        Box { W: ref w, H: ref h } => {
            held = w
            discard *h
        }
        Dot => {
        }
    }
    discard *held`), "scope"},
		{"kept in a struct", fnBody("s0: Figure, other: int", `    let s := s0
    let mut held := Kept { At: ref other }
    match s {
        Box { W: ref w } => {
            held = Kept { At: w }
        }
        Dot => {
        }
    }
    discard *held.At`), "scope"},
		{"returned from a local", "fn F(s0: Figure) ref int {\n    let s := s0\n    match s {\n        Box { W: ref w } => {\n            return w\n        }\n        Dot => {\n            panic \"no\"\n        }\n    }\n}\n", "branch-scoped"},
	})
}
