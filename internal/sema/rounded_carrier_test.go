package sema

import (
	"strings"
	"testing"
)

// An explicit mode reaches decimal and binary-float targets: constants are
// rounded once, a proven conversion needs no try, and a contract of the target
// is checked on the rounded value.
// Rules: rules/types/units.md — § 30(4)–(5); rules/types/contracts.md — § 13.1.
func TestRoundedDecimalAndFloatTargets(t *testing.T) {
	_, plans, errors := roundedConversionValues(t, `
type Small int32 range 0..10

fn Convert(n: int32) void {
    let speed := decimal<Hz>(100<rpm>, RoundingMode.Floor)
    let single := float32(0.1m, RoundingMode.TowardZero)
    let proven := decimal(n, RoundingMode.Ceil)
    let small := Small(3.7m, RoundingMode.Floor)
}
`)
	for _, err := range errors {
		if !strings.Contains(err.Error(), "never used") {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if plan := plans["speed"]; plan.Decimal == nil || plan.Decimal.Coefficient.String() != "1666666666666666666" || plan.Decimal.Scale != 18 {
		t.Errorf("speed = %+v, want 1.666666666666666666", plan.Decimal)
	}
	if plan := plans["single"]; plan.Value == nil || plan.Checked {
		t.Errorf("single is not a rounded constant: %+v", plan)
	}
	if plans["proven"].Checked {
		t.Error("an int32 always fits a decimal")
	}
}

// Rules: rules/types/units.md — § 30(5); rules/types/contracts.md — § 13.1.
func TestRoundedCarrierRejections(t *testing.T) {
	for _, test := range []struct{ name, body, want string }{
		{"contract", "type Small int32 range 0..10\nfn F() void { let a := Small(10.2m, RoundingMode.Ceil) }", "Small"},
		{"fixed scale", "type Price decimal scale 2\nfn F(v: decimal) void { let a := Price(v, RoundingMode.Floor) }", "not implemented yet"},
		{"needs try", "fn F(v: decimal) void { let a := float64<Hz>(v, RoundingMode.Floor)\n let b := int32(v, RoundingMode.Floor) }", "try"},
	} {
		_, _, errors := roundedConversionValues(t, "\n"+test.body+"\n")
		found := false
		for _, err := range errors {
			found = found || strings.Contains(err.Error(), test.want)
		}
		if !found {
			t.Errorf("%s: errors %v do not mention %q", test.name, errors, test.want)
		}
	}
}
