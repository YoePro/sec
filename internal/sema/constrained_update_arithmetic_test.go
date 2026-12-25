package sema

import "testing"

// Under try, neither the operator nor the contracts of a constrained update
// can panic; the operand and the untried form keep their own effects.
// Rules: rules/types/contracts.md — § 12(3); rules/foundations/operators.md — § 87(4);
// rules/errors/panic.md — § 21 "@noPanic".
func TestConstrainedUpdateArithmeticIsNotAPanic(t *testing.T) {
	prelude := `type Small int8 range 0..100
type Cents decimal scale 2 range 0.00..9.50
type Box struct { v: Small }
`
	checkConformance(t, prelude, []conformanceCase{
		{"local", `@noPanic
fn F(a: Small, b: Small) void { let mut p := a
    try p += b { Err(_) => { } }
    discard p }`, ""},
		{"division", `@noPanic
fn F(a: Small, b: Small) void { let mut p := a
    try p /= b { Err(_) => { } }
    discard p }`, ""},
		{"field", `@noPanic
fn F(box: ref mut Box, b: Small) void { try box.v *= b { Err(_) => { } } }`, ""},
		{"referent", `@noPanic
fn F(r: ref mut Small, b: Small) void { try *r -= b { Err(_) => { } } }`, ""},
		{"fixed scale decimal", `@noPanic
fn F(a: Cents, b: Cents) void { let mut p := a
    try p += b { Err(_) => { } }
    discard p }`, ""},
		{"propagated", `@noPanic
fn F(a: Small, b: Small) Result[Small, ContractError] { let mut p := a
    try p += b
    return Ok(p) }`, ""},
		{"operand keeps its panic", `@noPanic
fn F(a: Small, b: Small, n: int8) void { let mut p := a
    try p += b - b { Err(_) => { } }
    discard p
    discard n }`, "may-panic"},
		{"untried", `@noPanic
fn F(a: Small, b: Small) void { let mut p := a
    p += b
    discard p }`, "may-panic"},
	})
}
