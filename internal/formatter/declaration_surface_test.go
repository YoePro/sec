package formatter

import "testing"

// Type declarations, generic lists, implements lists, documentation, and
// alignment boundaries inside aggregate declarations.
// Rules: rules/tooling/formatter.md — § 15(5), § 15(7), § 15(8), § 15(9),
// § 15(10), § 15(11), § 15(12).
func TestTypeDeclarationSurface(t *testing.T) {
	checkCanonicalCases(t, []canonicalCase{
		{rule: "15(5) documentation breaks an alignment group", input: "type Color enum {\n    Red = 1,\n    /** Green. */\n    LongGreen = 2,\n    Blue = 3,\n}\n\ntype S struct {\n    A: int,\n    /** Doc. */\n    LongName: int,\n    B: int,\n}\n", want: "type Color enum {\n    Red = 1,\n    /** Green. */\n    LongGreen = 2,\n    Blue      = 3,\n}\n\ntype S struct {\n    A: int,\n    /** Doc. */\n    LongName: int,\n    B:        int,\n}\n"},
		{rule: "15(7) multiline generic list", input: "fn Pick(value: Result[\n    int,\n    string\n]) int {\n    return 0\n}\n", want: "fn Pick(value: Result[\n    int,\n    string,\n]) int {\n    return 0\n}\n"},
		{rule: "15(8) clean multiline generic list kept", input: "fn Pick(value: Result[\n    int,\n    string,\n]) int {\n    return 0\n}\n", want: "fn Pick(value: Result[\n    int,\n    string,\n]) int {\n    return 0\n}\n"},
		{rule: "15(9) short implements list on the header", input: "impl Car implements Vehicle,Serializable, Inspectable {\n}\n", want: "impl Car implements Vehicle, Serializable, Inspectable {\n}\n"},
		{rule: "15(10) 15(12) compact continuation, no hanging indent", input: "impl Car implements Vehicle,\n                    Serializable, Inspectable {\n}\n", want: "impl Car implements Vehicle,\n    Serializable, Inspectable {\n}\n"},
		{rule: "15(11) vertical implements list", input: "impl Car implements\nVehicle,\nSerializable,\nInspectable {\n}\n", want: "impl Car implements\n    Vehicle,\n    Serializable,\n    Inspectable {\n}\n"},
	})
}

// Functions, methods, properties, lambdas, attributes, modifiers and foreign
// qualification.
// Rules: rules/tooling/formatter.md — § 16(2a), § 16(3), § 16(4), § 16(5),
// § 16(6), § 16(8), § 16(10), § 16(13), § 16(15), § 16(16), § 16(17),
// § 16(18), § 16(19), § 16(20).
func TestCallableDeclarationSurface(t *testing.T) {
	checkCanonicalCases(t, []canonicalCase{
		{rule: "16(2a) deliberate multiline parameters", input: "fn F(\n    a: int, bb: string) void {\n}\n", want: "fn F(\n    a:  int,\n    bb: string,\n) void {\n}\n"},
		{rule: "16(2a) mixed parameters that fit", input: "fn F(a: int,\n    bb: string) void {\n}\n", want: "fn F(a: int, bb: string) void {\n}\n"},
		{rule: "16(3) 16(4) aligned parameters, return type after `)`", input: "fn Read(fd: int32, buffer: RawPtr[byte], length: uint, flags: ReadFlagsOfSomeKind) Result[int64, IOError] {\n}\n", want: "fn Read(\n    fd:     int32,\n    buffer: RawPtr[byte],\n    length: uint,\n    flags:  ReadFlagsOfSomeKind,\n) Result[int64, IOError] {\n}\n", options: Options{LineWidth: 80}},
		{rule: "16(5) 16(6) implicit receiver, executable body", input: "impl Car {\n    fn Speed() int { return self.X }\n}\n", want: "impl Car {\n    fn Speed() int {\n        return self.X\n    }\n}\n"},
		{rule: "16(8) accessors keep their authored separation", input: "impl Car {\n    property Speed: int {\n        get {\n            return 1\n        }\n\n        set next {\n            discard next\n        }\n    }\n}\n", want: "impl Car {\n    property Speed: int {\n        get {\n            return 1\n        }\n\n        set next {\n            discard next\n        }\n    }\n}\n"},
		{rule: "16(10) lambda uses function formatting", input: "fn Use() void {\n    let double := fn(value: int) int { return value * 2 }\n}\n", want: "fn Use() void {\n    let double := fn(value: int) int {\n        return value * 2\n    }\n}\n"},
		{rule: "16(13) function types", input: "fn Use() void {\n    let check: fn(int,string)bool := Check\n}\n", want: "fn Use() void {\n    let check: fn(int, string) bool := Check\n}\n"},
		{rule: "16(15) 16(17) attribute order and attachment", input: "/** Summary. */\n@noPanic @noAlloc @noBlock\nfn Example() void {\n}\n", want: "/** Summary. */\n@noPanic\n@noAlloc\n@noBlock\nfn Example() void {\n}\n"},
		{rule: "16(16) long attribute arguments use call formatting", input: "@target(os: \"linux\", arch: \"amd64\", cpu: \"cortex-a72\", device: \"some-device\", board: \"b\")\nfn Wide() void {\n}\n", want: "@target(\n    os: \"linux\",\n    arch: \"amd64\",\n    cpu: \"cortex-a72\",\n    device: \"some-device\",\n    board: \"b\",\n)\nfn Wide() void {\n}\n", options: Options{LineWidth: 60}},
		{rule: "16(18) 16(19) modifiers stay on the declaration line", input: "unsafe   fn ReadRaw() void {\n}\nextern  \"C\" fn write(fd: int32, buffer: RawPtr[byte], length: uint) int64\n", want: "unsafe fn ReadRaw() void {\n}\nextern \"C\" fn write(fd: int32, buffer: RawPtr[byte], length: uint) int64\n"},
		{rule: "16(20) C qualification", input: "extern \"C\" fn GetVersion(length: c::stddef::size_t) c::int\n", want: "extern \"C\" fn GetVersion(length: c::stddef::size_t) c::int\n"},
	})
}
