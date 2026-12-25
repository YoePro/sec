package sema

import "testing"

// Compile-time evaluation builds, reads and changes detached registers with
// the bits the running program would produce. A case that selects an array
// length from the evaluated value fails with a type error on a wrong value;
// register_constants.sec compares every form with its runtime counterpart.
//
// Rules:
//   - rules/declarations/registers.md — §§ 5, 7-8, 12.3
//   - rules/compiler/compile_time_evaluation.md — §§ 9, 32
func TestCompileTimeRegisterValues(t *testing.T) {
	const prelude = `
enum Mode bit[2] {
    Off = 0,
    On = 1,
    Auto = 2,
}
type Flags register[4] {
    Ready: bit,
    Mode:  Mode,
    Fault: bit,
}
type Header register[16] msb-first big-endian {
    Version: bit[4],
    Flags:   Flags,
    Length:  bit[8],
}
fn build(length: uint8) Header {
    let mut header := Header(0x5000)
    header.Length = length
    header.Flags.Mode = Mode.Auto
    return header
}
`
	use := func(constant, length string) string {
		return "let N := " + constant + "\nfn F(v: int[" + length + "]) void {\n    let w: int[N] := v\n    discard w\n}\n"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"a conversion keeps the bits", use("int(Header(0x0003))", "3"), ""},
		{"a signed reading extends the sign", use("0 - int32(Flags(0b1101))", "3"), ""},
		{"an unsigned reading does not", use("int(uint32(Flags(0b1101)))", "13"), ""},
		{"fields and nested fields", "let H := Header(0x5A12)\nstatic let V: int := int(H.Version)\nstatic let R: bool := build(7).Flags.Ready\n" + fnBody("", "if R { return V }"), ""},
		{"a wrong length is noticed", use("int(Header(0x0003))", "4"), "int[4]"},
		{"a static register value", "let H := build(9)\nstatic let T: Flags[2] := [Flags(1), Flags(2)]\n" + fnBody("", "if H.Flags.Ready || T[0].Fault { return 1 }"), ""},
		{"a constant pattern wider than the register", "let H := Flags(16)\n", "16"},
	})
}

// A path through static storage starts at the static, whose qualified name is
// no projection of a register, and a static member's initializer executes the
// conversions it contains.
//
// Rules:
//   - rules/declarations/static.md — §§ 8, 15-16
//   - rules/declarations/registers.md — § 7
func TestAssociatedStaticRegisters(t *testing.T) {
	const prelude = `
type Flags register[4] {
    Low:   bit[3],
    Fault: bit,
}
type Pair struct {
    A: uint8,
    F: Flags,
}
type Unit struct {
    Id: int,
}
impl Unit {
    static let mut State: Flags := Flags(1)
    static let mut Last: Pair := Pair { A: uint8(3), F: Flags(2) }
    static let Fixed: Flags := Flags(3)
}
`
	checkConformance(t, prelude, []conformanceCase{
		{"a field of a static register", fnBody("", "Unit.State.Low = 5\nUnit.Last.F.Fault = true\nUnit.Last.A = 1"), ""},
		{"an immutable static", fnBody("", "Unit.Fixed.Low = 5"), "Fixed"},
	})
}
