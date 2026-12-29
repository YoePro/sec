package sema

import (
	"math/big"
	"testing"
)

// Compile-time arithmetic on the wide formats rounds the exact result once and
// keeps the sign of zero; what has no finite value is left to run time.
// Rules: rules/platform/ffi.md — § 5;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13-20, 75, 82.
func TestWideFloatArithmetic(t *testing.T) {
	number := func(text string, bits int) DefaultConstant {
		exact, ok := new(big.Rat).SetString(text)
		if !ok {
			t.Fatal(text)
		}
		value, ok := wideFloatConstant(exact, text[0] == '-', bits)
		if !ok {
			t.Fatalf("%s does not fit %d bits", text, bits)
		}
		return value
	}
	for _, test := range []struct {
		left, op, right string
		bits            int
		want            string
	}{
		{"1", "/", "3", 80, "0.33333333333333333334"},
		{"1", "/", "3", 128, "0.3333333333333333333333333333333333173"},
		{"0.1", "+", "0.2", 80, "0.3"},
		{"1", "+", "1e-30", 80, "1"},
		{"1", "+", "1e-30", 128, "1.000000000000000000000000000001"},
		{"-7.5", "%", "2", 80, "-1.5"},
		{"1e4900", "*", "1e30", 80, "1e4930"},
		{"-0", "+", "-0", 80, "-0"},
		{"-0", "+", "0", 80, "0"},
		{"0", "*", "-1", 80, "-0"},
		{"-4", "%", "2", 128, "-0"},
	} {
		got, outcome := wideFloatArithmetic(test.op, number(test.left, test.bits), number(test.right, test.bits), test.bits)
		if want := number(test.want, test.bits); outcome != compileTimeEvaluated || got.Lexeme != want.Lexeme || got.Exact.Cmp(want.Exact) != 0 {
			t.Errorf("%s %s %s in %d bits = %s (%v), want %s", test.left, test.op, test.right, test.bits, got.Lexeme, outcome, want.Lexeme)
		}
	}
	for _, test := range [][3]string{{"1", "/", "0"}, {"1", "%", "0"}, {"1e4900", "*", "1e40"}} {
		if value, outcome := wideFloatArithmetic(test[1], number(test[0], 80), number(test[2], 80), 80); outcome == compileTimeEvaluated {
			t.Errorf("%v = %s", test, value.Lexeme)
		}
	}
}
