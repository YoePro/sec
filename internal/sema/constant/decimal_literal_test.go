package constant

import (
	"math"
	"math/big"
	"strings"
	"testing"
)

// TestDecimalLiteralBoundsExtremeExponents reads exponents of any length in
// bounded time: legal int32 scales keep their exact value, zero is exact at
// every scale, and a nonzero value beyond every legal scale is rejected
// without parsing the exponent into a host width or materializing a power of
// ten.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 7–8;
// rules/types/types.md — "Decimal scale" (MD-066 § 3(7)).
func TestDecimalLiteralBoundsExtremeExponents(t *testing.T) {
	huge := "1" + strings.Repeat("9", 4000)
	for _, test := range []struct {
		spelling    string
		ok          bool
		coefficient string
		scale       int64
		fits        bool
		fitScale    int32
	}{
		{"1e2147483647", true, "1", -2147483647, true, -2147483647},
		{"1e2147483648", true, "1", -2147483648, true, math.MinInt32},
		{"1e-2147483648", true, "1", 2147483648, false, 0},
		{"10e-2147483648", true, "10", 2147483648, true, math.MaxInt32},
		{"0e99999999999", true, "0", -99999999999, true, math.MinInt32},
		{"0e-" + huge, true, "0", maxDecimalLiteralExponent + 1, true, math.MaxInt32},
		{"0e" + huge, true, "0", -(maxDecimalLiteralExponent + 1), true, math.MinInt32},
		{"1e" + huge, false, "", 0, false, 0},
		{"1e-" + huge, false, "", 0, false, 0},
		{"1e1x", false, "", 0, false, 0},
	} {
		name := test.spelling
		if len(name) > 32 {
			name = name[:32]
		}
		t.Run(name, func(t *testing.T) {
			coefficient, scale, ok := DecimalLiteral(test.spelling)
			if ok != test.ok {
				t.Fatalf("DecimalLiteral ok = %v, want %v", ok, test.ok)
			}
			if !ok {
				return
			}
			if coefficient.String() != test.coefficient || scale != test.scale {
				t.Fatalf("DecimalLiteral = %s scale %d, want %s scale %d", coefficient, scale, test.coefficient, test.scale)
			}
			_, fitScale, fits := FitDecimal(coefficient, scale, 64)
			if fits != test.fits || fits && fitScale != test.fitScale {
				t.Fatalf("FitDecimal = scale %d fits %v, want scale %d fits %v", fitScale, fits, test.fitScale, test.fits)
			}
		})
	}
}

// TestNegateDecimalAtExtremeLegalScales folds unary minus of any legal
// decimal in constant time and keeps the operand's scale; the most negative
// coefficient still takes the general exact fit.
// Rules: rules/foundations/operators.md — "Decimal arithmetic" (MD-066 § 3).
func TestNegateDecimalAtExtremeLegalScales(t *testing.T) {
	for _, scale := range []int64{math.MaxInt32, math.MinInt32, -2147483646, 0} {
		coefficient, resultScale, failure, ok := NegateDecimal(bigInt("15"), scale, 128)
		if !ok || failure != "" || coefficient.String() != "-15" || resultScale != scale {
			t.Fatalf("NegateDecimal(15, %d) = %v %d %q %v", scale, coefficient, resultScale, failure, ok)
		}
	}
	// -(-2^63) needs 64 magnitude bits and has no trailing zero to move.
	if coefficient, _, failure, ok := NegateDecimal(bigInt("-9223372036854775808"), 0, 64); !ok || failure == "" {
		t.Fatalf("NegateDecimal(min int64) = %v %q %v, want a failure", coefficient, failure, ok)
	}
}

func bigInt(text string) *big.Int {
	value, _ := new(big.Int).SetString(text, 10)
	return value
}
