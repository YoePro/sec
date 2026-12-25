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
