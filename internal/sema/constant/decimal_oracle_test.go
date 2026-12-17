package constant

import (
	"testing"

	"sec/internal/testsupport"
)

// EvaluateDecimal, the compile-time engine Sema folds decimal constants
// with, agrees with the independent rational oracle on generated operations
// of both coefficient widths: value, selected scale and ArithmeticError
// variant (MD-066 §§ 3, 5; MD-067 § 7).
func TestEvaluateDecimalMatchesIndependentOracle(t *testing.T) {
	for _, bits := range []int{64, 128} {
		for _, test := range testsupport.GenerateDecimalOracleCases(int64(bits)*7919, 6000, bits) {
			coefficient, scale, failure, ok := EvaluateDecimal(test.Op, test.A, test.AScale, test.B, test.BScale, bits)
			if !ok {
				t.Fatalf("%d bits: %s e-%d %s %s e-%d not evaluated", bits, test.A, test.AScale, test.Op, test.B, test.BScale)
			}
			if string(failure) != test.Want.Failure ||
				failure == "" && (coefficient.Cmp(test.Want.Coefficient) != 0 || scale != test.Want.Scale) {
				t.Fatalf("%d bits: %s e-%d %s %s e-%d = (%v e-%d, %q), oracle (%v e-%d, %q)", bits, test.A, test.AScale, test.Op, test.B, test.BScale,
					coefficient, scale, failure, test.Want.Coefficient, test.Want.Scale, test.Want.Failure)
			}
		}
	}
}
