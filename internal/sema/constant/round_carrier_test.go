package constant

import (
	"math/big"
	"testing"
)

// floorRational rounds toward negative infinity.
// Rules: rules/types/units.md — § 30(4).
func floorRational(value *big.Rat) *big.Int {
	return new(big.Int).Div(value.Num(), value.Denom())
}

// An exact value keeps the scale nearest the preferred one; any other takes the
// finest scale that fits, and a lost whole-number digit is a failure.
// Rules: rules/types/units.md — § 30(4)–(5);
// rules/foundations/operators.md — § 27.2(2)–(3).
func TestRoundDecimalSelectsScale(t *testing.T) {
	for _, test := range []struct {
		value       string
		preferred   int
		coefficient string
		scale       int
		ok          bool
	}{
		{"3/2", 1, "15", 1, true},
		{"3/2", 0, "15", 1, true},
		{"1/3", 0, "3333333333333333333", 19, true},
		{"-1/3", 0, "-3333333333333333334", 19, true},
		{"100000000000000000001/3", 0, "", 0, false},
	} {
		value, _ := new(big.Rat).SetString(test.value)
		coefficient, scale, ok := RoundDecimal(value, test.preferred, 64, floorRational)
		if ok != test.ok || ok && (coefficient.String() != test.coefficient || scale != test.scale) {
			t.Errorf("RoundDecimal(%s, %d) = %v, %d, %v; want %s, %d, %v", test.value, test.preferred, coefficient, scale, ok, test.coefficient, test.scale, test.ok)
		}
	}
}

// Rules: rules/types/units.md — § 30(4)–(5); rules/types/types.md — § 25.3(4).
func TestRoundFloatRoundsOnce(t *testing.T) {
	tenth := big.NewRat(1, 10)
	rounded, ok := RoundFloat(tenth, 64, floorRational)
	if !ok || rounded.Cmp(tenth) >= 0 {
		t.Fatalf("floor of 1/10 = %v, %v; want a smaller binary64 value", rounded, ok)
	}
	nearest, _ := tenth.Float64()
	if above := new(big.Rat).SetFloat64(nearest); above.Cmp(tenth) <= 0 || rounded.Cmp(above) == 0 {
		t.Fatalf("floor of 1/10 returned the nearest value %v", rounded)
	}
	huge := new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), 130))
	if _, ok := RoundFloat(huge, 32, floorRational); ok {
		t.Fatal("2^130 fits no binary32 value")
	}
}
