package testsupport

import (
	"math/big"
	"testing"
)

// The oracle reproduces the normative MD-066 § 5(6) table and the MD-067
// § 7(3) failure classes, so the differential tests built on it compare
// against the rulebook rather than against the compiler.
func TestDecimalOracleMatchesRulebookExamples(t *testing.T) {
	for _, test := range []struct {
		op                   string
		a, aScale, b, bScale int64
		coefficient, scale   string
		failure              string
	}{
		{"/", 1, 0, 3, 0, "3333333333333333333", "19", ""},
		{"/", 2, 0, 3, 0, "6666666666666666667", "19", ""},
		{"/", 1000000000, 0, 3, 0, "3333333333333333333", "10", ""},
		{"/", 1, 0, 8, 0, "125", "3", ""},
		{"/", 1, 0, 0, 0, "", "", "DivisionByZero"},
		{"%", 55, 1, 20, 1, "15", "1", ""},
		{"%", -55, 1, 20, 1, "-15", "1", ""},
		{"*", 0, 2, 5, 3, "0", "3", ""},
		{"*", 12, 1, 3, 2, "36", "3", ""},
		{"+", 125, 2, 5, 1, "175", "2", ""},
		{"*", 9223372036854775807, 0, 3, 0, "", "", "PrecisionExhausted"},
		{"/", 100000000000000000, -3, 3, 0, "", "", "PrecisionExhausted"},
	} {
		got := DecimalOracle(test.op, big.NewInt(test.a), test.aScale, big.NewInt(test.b), test.bScale, 64)
		if !got.Decided || got.Failure != test.failure {
			t.Fatalf("%d e-%d %s %d e-%d: %+v, want failure %q", test.a, test.aScale, test.op, test.b, test.bScale, got, test.failure)
		}
		if test.failure == "" && (got.Coefficient.String() != test.coefficient || big.NewInt(got.Scale).String() != test.scale) {
			t.Fatalf("%d e-%d %s %d e-%d = %s e-%d, want %s e-%s", test.a, test.aScale, test.op, test.b, test.bScale, got.Coefficient, got.Scale, test.coefficient, test.scale)
		}
	}
}
