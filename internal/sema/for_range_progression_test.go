package sema

import "testing"

// The direction and zero checks of an explicit step apply to every
// compile-time known float or decimal value, not only to literals.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 26, 28.
func TestScalarRangeStepContracts(t *testing.T) {
	const prelude = `
let Zero: float := 0.0g
let Down: float := -0.5g
let Tick: decimal := 0.25m
fn Use(x: float) void { discard x }
fn Pay(x: decimal) void { discard x }
`
	loop := func(header, body string) string { return fnBody("", "for x in "+header+" { "+body+" }") }
	checkConformance(t, prelude, []conformanceCase{
		{"float", loop("0.0g..1.0g step 0.5g", "Use(x)"), ""},
		{"float descending", loop("1.0g..<0.0g step Down", "Use(x)"), ""},
		{"decimal", loop("0m..1m step Tick", "Pay(x)"), ""},
		{"runtime bounds", fnBody("a: float, b: float", "for x in a..b step 0.5g { Use(x) }"), ""},
		{"missing step", loop("0.0g..1.0g", "Use(x)"), "requires an explicit step"},
		{"missing decimal step", loop("0m..1m", "Pay(x)"), "requires an explicit step"},
		{"zero literal", loop("0.0g..1.0g step 0.0g", "Use(x)"), "must not be zero"},
		{"zero constant", loop("0.0g..1.0g step Zero", "Use(x)"), "must not be zero"},
		{"wrong direction literal", loop("0m..1m step -0.5m", "Pay(x)"), "for ascending range step must be positive"},
		{"wrong direction constant", loop("0.0g..1.0g step Down", "Use(x)"), "for ascending range step must be positive"},
		{"wrong direction descending", loop("1m..0m step Tick", "Pay(x)"), "for descending range step must be negative"},
		{"wrong step type", loop("0.0g..1.0g step Tick", "Use(x)"), "for range step must be float"},
	})
}

// A decimal constant that the grid or a contract of its type excludes is
// rejected where it is used, also as the step of a range.
// Rules: rules/types/contracts.md — §§ 12(1), 16; rules/types/types.md — § 45A.
func TestFixedScaleDecimalConstantPlacement(t *testing.T) {
	const prelude = `
type Price decimal scale 2
type Share decimal range 0.0..1.0
type Holder struct { price: Price }
fn Pay(x: Price) void { discard x }
`
	checkConformance(t, prelude, []conformanceCase{
		{"on the grid", fnBody("", "let a: Price := 0.25 discard a"), ""},
		{"trailing zero", fnBody("", "let a: Price := 0.250 discard a"), ""},
		{"off the grid", fnBody("", "let a: Price := 0.255 discard a"), "0.255 cannot be used as Price without rounding to scale 2"},
		{"inferred scale", fnBody("", "let a: Share := 0.25 discard a"), "0.25 cannot be used as Share without rounding to scale 1"},
		{"outside the range", fnBody("", "let a: Share := 1.5 discard a"), "1.5 violates range"},
		{"field", fnBody("", "let h := Holder { price: 1.555 } discard h"), "1.555 cannot be used as Price without rounding to scale 2"},
		{"argument", fnBody("", "Pay(0.001)"), "0.001 cannot be used as Price"},
		{"step", fnBody("a: Price, b: Price", "for x in a..b step 0.05 { Pay(x) }"), ""},
		{"step off the grid", fnBody("a: Price, b: Price", "for x in a..b step 0.005 { Pay(x) }"), "0.005 cannot be the range step of Price"},
	})
}

// What a range leaves to the running program: a step that may be zero, and the
// contracts of its type that the progression does not keep by itself.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 24, 26;
// rules/types/contracts.md — § 13.1; rules/errors/panic.md — § 21.
func TestRangeProgressionPanics(t *testing.T) {
	const prelude = `
type Port int range 1..10
type Odd int odd
type Fives int multipleOf 5
type Few int in [1, 2, 4]
type Stride int range 1..8
`
	quiet := func(parameters, header string) string {
		return "@noPanic\nfn Walk(" + parameters + ") void { " + header + " { discard x } }"
	}
	const zeroStep, contract = "may-panic-bounds", "may-panic-contract"
	checkConformance(t, prelude, []conformanceCase{
		{"plain", quiet("a: int, b: int", "for x in a..b"), ""},
		{"constant step", quiet("a: int, b: int", "for x in a..b step -3"), ""},
		{"runtime step", quiet("a: int, s: int", "for x in 0..a step s"), zeroStep},
		{"unsigned runtime step", quiet("a: uint, s: uint", "for x in 0u..a step s"), zeroStep},
		{"positive step type", quiet("a: int, s: Stride", "for x in 0..a step int(s)"), ""},
		{"tested step", quiet("a: int, s: int", "if s > 0 { for x in 0..a step s { discard x } } for x in 0..a"), ""},
		{"range contract", quiet("a: Port, b: Port", "for x in a..b"), ""},
		{"odd by one", quiet("a: Odd, b: Odd", "for x in a..b"), contract},
		{"odd by two", quiet("a: Odd, b: Odd", "for x in a..b step 2"), ""},
		{"multiple kept", quiet("a: Fives, b: Fives", "for x in a..b step 10"), ""},
		{"multiple lost", quiet("a: Fives, b: Fives", "for x in a..b step 3"), contract},
		{"membership", quiet("a: Few, b: Few", "for x in a..b"), contract},
	})
}
