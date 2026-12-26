package sema

import (
	"strings"
	"testing"
)

// The owned constructors exist only where the plan provides backing; a
// supplied buffer needs no provider, and every constructor checks its own
// argument.
//
// Rules: rules/memory/arena.md — §§ 10(5)-(9), 11(1)-(4), 12(3)-(7), 13(7), 14(1)-(2).
func TestArenaConstructorPolicyMatrix(t *testing.T) {
	const buffer = "let mut data: byte[64]\n    "
	for _, test := range []struct{ name, body, hosted, embedded string }{
		{"with capacity", "let mut a := try Arena.WithCapacity(64)\n    a.Reset()", "", "Arena.WithCapacity needs backing from an allocation provider"},
		{"growable", "let mut a := try Arena.Growable(64)\n    a.Reset()", "", "Arena.Growable needs backing from an allocation provider"},
		{"handled result", "match Arena.WithCapacity(64) { Ok(_) => {}\n        Err(_) => {} }", "", "Arena.WithCapacity needs backing"},
		{"zero capacity", "let mut a := try Arena.WithCapacity(0)\n    a.Reset()", "", "Arena.WithCapacity needs backing"},
		{"capacity type", "let mut a := try Arena.WithCapacity(1.5)\n    a.Reset()", "capacity must be uint", "capacity must be uint"},
		{"capacity arity", "let mut a := try Arena.Growable()\n    a.Reset()", "expects 1 argument", "expects 1 argument"},
		{"unhandled failure", "let mut a := Arena.WithCapacity(64)\n    a.Reset()", "Reset", "Arena.WithCapacity needs backing"},
		{"buffer", buffer + "let mut a := Arena.FromBuffer(ref mut data[..])\n    a.Reset()", "", ""},
		{"empty buffer", "let mut data: byte[0]\n    let mut a := Arena.FromBuffer(ref mut data[..])\n    a.Reset()", "", ""},
		{"shared buffer", buffer + "let mut a := Arena.FromBuffer(ref data[..])\n    a.Reset()", "requires mutable contiguous byte storage", "requires mutable contiguous byte storage"},
		{"immutable buffer", "let data: byte[4] := [1, 2, 3, 4]\n    let mut a := Arena.FromBuffer(ref mut data[..])\n    a.Reset()", "immutable", "immutable"},
		{"other elements", "let mut data: int[4]\n    let mut a := Arena.FromBuffer(ref mut data[..])\n    a.Reset()", "requires mutable contiguous byte storage", "requires mutable contiguous byte storage"},
		{"temporary buffer", "let mut a := Arena.FromBuffer(Bytes())\n    a.Reset()", "not a temporary", "not a temporary"},
		{"buffer used while controlled", buffer + "let mut a := Arena.FromBuffer(ref mut data[..])\n    data[0] = 1\n    a.Reset()", "borrowed", "borrowed"},
		{"default", "let mut a := Arena {}\n    a.Reset()", "", ""},
	} {
		source := "module main\n\nfn Bytes() byte[4] { return [1, 2, 3, 4] }\nfn Use(b: byte) void { discard b }\n\nfn F() Result[void, AllocationError] {\n    " + test.body + "\n    return Ok()\n}\n"
		for profile, want := range map[string]string{"hosted": test.hosted, "embedded-arena": test.embedded} {
			t.Run(test.name+"/"+profile, func(t *testing.T) {
				_, errors := analyzeArenaDefaults(t, profile, source)
				got := strings.Join(errors, "\n")
				if want == "" && got != "" || !strings.Contains(got, want) {
					t.Fatalf("want %q, got %q", want, got)
				}
			})
		}
	}
}
