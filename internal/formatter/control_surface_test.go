package formatter

import "testing"

// Indexing, switch, loops, defer and unsafe blocks.
// Rules: rules/tooling/formatter.md — § 17(11), § 18(10a), § 18(11),
// § 18(13), § 18(14), § 18(15), § 19(7), § 19(8), § 19(9), § 19(10),
// § 19(11), § 19(12), § 19(13).
func TestControlFlowSurface(t *testing.T) {
	switchSource := "fn F(a: int) void {\nswitch a {\ncase 1:\nA()\n\ncase 2:\nB()\ndefault:\nC()\n}\n}\n"
	checkCanonicalCases(t, []canonicalCase{
		{rule: "17(11) indexing gains no trailing comma", input: "fn F(grid: int[3][3], a: int) int {\n    return grid[Index(a,\n        1)][2]\n}\n", want: "fn F(grid: int[3][3], a: int) int {\n    return grid[Index(a, 1)][2]\n}\n"},
		{rule: "18(10a) 18(11) switch levels, structured keeps a case gap", input: switchSource, want: "fn F(a: int) void {\n    switch a {\n        case 1:\n            A()\n\n        case 2:\n            B()\n        default:\n            C()\n    }\n}\n"},
		{rule: "18(10a) switch levels follow the indentation width", input: switchSource, want: "fn F(a: int) void {\n  switch a {\n    case 1:\n      A()\n\n    case 2:\n      B()\n    default:\n      C()\n  }\n}\n", options: Options{IndentationWidth: 2}},
		{rule: "18(11) compact removes the case gap", input: switchSource, want: "fn F(a: int) void {\n    switch a {\n        case 1:\n            A()\n        case 2:\n            B()\n        default:\n            C()\n    }\n}\n", options: Options{VerticalStyle: VerticalCompact, IndentationWidth: 4}},
		{rule: "18(11) a comment keeps the case gap in compact", input: "fn F(a: int) void {\n    switch a {\n        case 1:\n            A()\n\n        // two\n        case 2:\n            B()\n    }\n}\n", want: "fn F(a: int) void {\n    switch a {\n        case 1:\n            A()\n\n        // two\n        case 2:\n            B()\n    }\n}\n", options: Options{VerticalStyle: VerticalCompact, IndentationWidth: 4}},
		{rule: "18(13) 18(15) loops, break and continue", input: "fn F(a: int) void {\n    for i in 0..<3 {\n        if i == a { break }\n        continue\n    }\n}\n", want: "fn F(a: int) void {\n    for i in 0..<3 {\n        if i == a {\n            break\n        }\n        continue\n    }\n}\n"},
		{rule: "18(14) long conditions continue", input: "fn F(alpha: bool, bravo: bool, charlie: bool) void {\n    while alpha && bravo &&\n    charlie {\n        Step()\n    }\n}\n", want: "fn F(alpha: bool, bravo: bool, charlie: bool) void {\n    while alpha && bravo &&\n        charlie {\n        Step()\n    }\n}\n"},
		{rule: "19(7)-(10) defer blocks", input: "fn F() void {\n    let f := Open()\n    defer { f.Close() }\n    defer { Log() }\n    Work()\n}\n", want: "fn F() void {\n    let f := Open()\n    defer {\n        f.Close()\n    }\n    defer {\n        Log()\n    }\n    Work()\n}\n"},
		{rule: "19(11) 19(13) unsafe blocks keep their boundary", input: "fn F() void {\n    Before()\n    unsafe { RawOperation() }\n    After()\n}\n", want: "fn F() void {\n    Before()\n    unsafe {\n        RawOperation()\n    }\n    After()\n}\n"},
		{rule: "19(12) unsafe fn", input: "unsafe  fn ReadRaw() void { RawOperation() }\n", want: "unsafe fn ReadRaw() void {\n    RawOperation()\n}\n"},
	})
}
