package constant

import (
	"math/big"
	"math/rand"
	"testing"
)

// The patterns a C compiler gives the same `long double` literals, with the
// limits, subnormals, ties and signed zero of both formats.
// Rules: rules/platform/ffi.md — § 5;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13–19.
func TestWideFloatLiteralBits(t *testing.T) {
	for _, test := range []struct {
		literal   string
		format    uint16
		high, low uint64
	}{
		{"0.1", 80, 0x3FFB, 0xCCCCCCCCCCCCCCCD},
		{"0.1g", 80, 0x3FFB, 0xCCCCCCCCCCCCCCCD},
		{"1_0.0", 80, 0x4002, 0xA000000000000000},
		{"-2.5", 80, 0xC000, 0xA000000000000000},
		{"0.0", 80, 0, 0},
		{"-0.0", 80, 0x8000, 0},
		{"1.18973149535723176502e+4932", 80, 0x7FFE, 0xFFFFFFFFFFFFFFFF},
		{"3.36210314311209350626e-4932", 80, 1, 0x8000000000000000},
		{"3.6451995318824746025e-4951", 80, 0, 1},
		{"1.0e-6000", 80, 0, 0},
		{"1.0e-999999999", 80, 0, 0},
		{"18446744073709551617.0", 80, 0x403F, 0x8000000000000000}, // a tie keeps the even neighbour
		{"18446744073709551619.0", 80, 0x403F, 0x8000000000000002},
		{"0.1", 128, 0x3FFB999999999999, 0x999999999999999A},
		{"1.0", 128, 0x3FFF000000000000, 0},
		{"-0.0", 128, 0x8000000000000000, 0},
		{"1.18973149535723176508575932662800702e4932", 128, 0x7FFEFFFFFFFFFFFF, 0xFFFFFFFFFFFFFFFF},
		{"6.47517511943802511092443895822764655e-4966", 128, 0, 1},
	} {
		high, low, err := WideFloatLiteralBits(test.literal, test.format)
		if err != nil || high != test.high || low != test.low {
			t.Errorf("%s in %d bits: %x %016x %v, want %x %016x", test.literal, test.format, high, low, err, test.high, test.low)
		}
	}
	for _, literal := range []string{"1.2e4932", "1.0e999999999"} {
		for _, format := range []uint16{80, 128} {
			if _, _, err := WideFloatLiteralBits(literal, format); err == nil {
				t.Errorf("%s fits %d bits", literal, format)
			}
		}
	}
	if _, _, err := WideFloatLiteralBits("1.0", 64); err == nil {
		t.Error("binary64 is no wide format")
	}
}

// big.Float rounds normal values of the same precision independently.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13–19.
func TestRoundWideFloatMatchesBigFloat(t *testing.T) {
	random := rand.New(rand.NewSource(80))
	for range 4000 {
		top, bottom := new(big.Int).Rand(random, new(big.Int).Lsh(big.NewInt(1), uint(1+random.Intn(300)))), new(big.Int).Rand(random, new(big.Int).Lsh(big.NewInt(1), uint(1+random.Intn(300))))
		value := new(big.Rat).SetFrac(top, bottom.Add(bottom, big.NewInt(1)))
		if random.Intn(2) == 0 {
			value.Neg(value)
		}
		for format, precision := range map[uint16]uint{80: 64, 128: 113} {
			got, ok := RoundWideFloat(value, format)
			want, _ := new(big.Float).SetPrec(precision).SetRat(value).Rat(nil)
			if !ok || got.Cmp(want) != 0 {
				t.Fatalf("%s in %d bits: %s, want %s", value, format, got, want)
			}
			if WideFloatExact(value, format) != (value.Cmp(want) == 0) || !WideFloatExact(got, format) {
				t.Fatalf("%s in %d bits: wrong exactness", value, format)
			}
		}
	}
}
