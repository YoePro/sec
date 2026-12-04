package formatter

import "testing"

// Ownership and borrow markers, unit declarations and annotations, assert,
// ranges with step, and test declarations.
// Rules: rules/tooling/formatter.md — § 21(1), § 21(6), § 21(8)–(12),
// § 22(7)–(10), § 23(2), § 23(6)–(8), § 24(1), § 24(3), § 24(5)–(9).
func TestOwnershipUnitAndTestSurface(t *testing.T) {
	checkCanonicalCases(t, []canonicalCase{
		{rule: "21(1) 21(10) 21(11) parameter markers and borrow types", input: "fn Copy(source: ref   Buffer, target: ref  mut Buffer, ->  owned: Buffer) void {\n}\n", want: "fn Copy(source: ref Buffer, target: ref mut Buffer, ->owned: Buffer) void {\n}\n"},
		{rule: "21(6) 21(8) 21(9) 21(12) call and return sites", input: "fn Use(context: int, buffer: Buffer) Buffer {\n    Send(\n        context,\n        <-  buffer\n    )\n    Send(CreateBuffer())\n    let view := ref   buffer\n    return CreateBuffer()\n}\n", want: "fn Use(context: int, buffer: Buffer) Buffer {\n    Send(\n        context,\n        <-buffer,\n    )\n    Send(CreateBuffer())\n    let view := ref buffer\n    return CreateBuffer()\n}\n"},
		{rule: "22(7)-(10) unit declarations, annotations and runtime arithmetic", input: "unit   m  decimal physical\nunit s decimal physical\n\nfn F(distance: decimal< m >, time: decimal<s>) decimal<m / s> {\n    let speed: decimal< m/s > := distance/time\n    return speed\n}\n", want: "unit m decimal physical\nunit s decimal physical\n\nfn F(distance: decimal<m>, time: decimal<s>) decimal<m/s> {\n    let speed: decimal<m/s> := distance / time\n    return speed\n}\n"},
		{rule: "23(2) assert message", input: "fn F(value: int) void {\n    assert value > 0,\"value must be positive\"\n}\n", want: "fn F(value: int) void {\n    assert value > 0, \"value must be positive\"\n}\n"},
		{rule: "23(6)-(8) ranges stay on one line", input: "fn F() void {\n    for i in LowerBoundary()..UpperBoundary()   step 5 {\n        Step(i)\n    }\n}\n", want: "fn F() void {\n    for i in LowerBoundary()..UpperBoundary() step 5 {\n        Step(i)\n    }\n}\n", options: Options{LineWidth: 40}},
		{rule: "24(1) 24(3) test declaration form", input: "test   \"Request parses GET\"{\n    Run()\n}\n", want: "test \"Request parses GET\" {\n    Run()\n}\n"},
		{rule: "24(5) 24(6) 24(9) long names and subtests", input: "test \"The parser correctly preserves all comments surrounding a malformed generic declaration\" {\n    testing.Run(\"sub\", fn() void { Check() })\n}\n", want: "test \"The parser correctly preserves all comments surrounding a malformed generic declaration\" {\n    testing.Run(\"sub\", fn() void {\n        Check()\n    })\n}\n", options: Options{LineWidth: 60}},
		{rule: "24(7) tests separate like functions", input: "test \"a\" {\n    A()\n}\ntest \"b\" {\n    B()\n}\n/** Documented. */\ntest \"c\" {\n    C()\n}\n", want: "test \"a\" {\n    A()\n}\ntest \"b\" {\n    B()\n}\n\n/** Documented. */\ntest \"c\" {\n    C()\n}\n"},
		{rule: "24(8) compact adds no separation and keeps an existing one", input: "test \"a\" {\n    A()\n}\n\ntest \"b\" {\n    B()\n}\n/** Documented. */\ntest \"c\" {\n    C()\n}\n", want: "test \"a\" {\n    A()\n}\n\ntest \"b\" {\n    B()\n}\n/** Documented. */\ntest \"c\" {\n    C()\n}\n", options: Options{VerticalStyle: VerticalCompact, IndentationWidth: 4}},
	})
}

// A historical attribute-based test function is not canonical test syntax and
// neither ordinary formatting nor Language Corrections turn it into a
// `test "..." {}` declaration.
// Rules: rules/tooling/formatter.md — § 24(10), § 24(11).
func TestLegacyTestFunctionIsNotConverted(t *testing.T) {
	input := "module main\n\n@test\nfn TestParsesGet() void {\n    Run()\n}\n"
	for _, options := range []Options{{}, {Fix: true}} {
		got := Format(Source{Text: input}, options).Text
		if got != input {
			t.Errorf("options %+v changed the legacy test function:\n%s", options, got)
		}
	}
}
