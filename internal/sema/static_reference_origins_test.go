package sema

import "testing"

// A reference to static storage may leave the function whichever way the
// storage is named and wherever its declaration stands; one to a local may
// not.
//
// Rules:
//   - rules/declarations/static.md — §§ 3, 5A, 6-8, 16
//   - rules/memory/lifetime_analysis.md — § 28
func TestReturnedStaticReferences(t *testing.T) {
	const prelude = `
type Meter struct {
    N: int,
}

impl Meter {
    static let mut Total := 60
    static let mut Row: int[3] := [1, 2, 3]
    static fn Sum() ref int {
        return ref Meter.Total
    }
}

fn Early() ref int {
    return ref Late
}
let mut Late := 4
let mut Rows: int[3] := [7, 8, 9]
`
	checkConformance(t, prelude, []conformanceCase{
		{"untyped storage declared later", "fn F() ref int {\n    return ref Late\n}\n", ""},
		{"array element", "fn F(i: int) ref mut int {\n    return ref mut Rows[i]\n}\n", ""},
		{"associated storage", "fn F() ref mut int {\n    return ref mut Meter.Total\n}\n", ""},
		{"associated element", "fn F(i: int) ref int {\n    return ref Meter.Row[i]\n}\n", ""},
		{"through another function", "fn F() ref int {\n    return Early()\n}\n", ""},
		{"through an associated function", "fn F() ref int {\n    return Meter.Sum()\n}\n", ""},
		{"local", "fn F() ref int {\n    let n := 1\n    return ref n\n}\n", "cannot return reference to local variable n"},
		{"local field", "fn F() ref int {\n    let m := Meter { N: 1 }\n    return ref m.N\n}\n", "cannot return reference to local variable m"},
	})
}
