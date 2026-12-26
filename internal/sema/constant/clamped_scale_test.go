package constant

import (
	"math"
	"math/big"
	"testing"
)

// The clamped product orders every integer of the domain like the exact one,
// also at the two ends of the scale range where the power is unusable.
// Rules: rules/types/contracts.md — § 16(3)-(4); rules/types/default_values.md — § 65A(2).
func TestScaleClampedKeepsIntegerOrder(t *testing.T) {
	values := []string{"1", "-1", "9", "10", "99/10", "-101/10", "1/3", "-2/3", "999", "1/1000", "-1001/1000", "0"}
	for _, text := range values {
		value, _ := new(big.Rat).SetString(text)
		for scale := int64(-8); scale <= 8; scale++ {
			power := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(max(scale, -scale)), nil))
			exact := new(big.Rat)
			if scale >= 0 {
				exact.Mul(value, power)
			} else {
				exact.Quo(value, power)
			}
			clamped := ScaleClamped(value, scale, 3)
			for c := int64(-999); c <= 999; c++ {
				integer := big.NewRat(c, 1)
				if got, want := integer.Cmp(clamped), integer.Cmp(exact); got != want {
					t.Fatalf("%s × 10^%d: %d compares %d with %s, want %d", text, scale, c, got, clamped, want)
				}
			}
		}
	}
	for _, test := range []struct {
		value string
		scale int64
		want  string
	}{
		{"5", math.MinInt32, "1/2"}, {"-5", math.MinInt32, "-1/2"},
		{"5", math.MaxInt32, "10000"}, {"-1/7", math.MaxInt32, "-10000"}, {"0", math.MinInt32, "0/1"},
	} {
		value, _ := new(big.Rat).SetString(test.value)
		want, _ := new(big.Rat).SetString(test.want)
		if got := ScaleClamped(value, test.scale, 3); got.Cmp(want) != 0 {
			t.Fatalf("%s × 10^%d = %s, want %s", test.value, test.scale, got, want)
		}
	}
}
