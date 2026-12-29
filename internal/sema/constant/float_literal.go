package constant

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// FloatLiteralBits rounds exact source text directly into binary32/binary64,
// with ties to even and no wider intermediate. Integer-form g literals denote
// exact mathematical integers; source overflow is rejected, gradual underflow
// and signed zero are retained. Both CTE and Semantic IR use this boundary.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§12–19,82.
func FloatLiteralBits(lexeme string, format uint16) (uint64, error) {
	if format != 32 && format != 64 {
		return 0, fmt.Errorf("float literal %s has no binary32/binary64 format", lexeme)
	}
	text := strings.ReplaceAll(lexeme, "_", "")
	text = strings.TrimSuffix(strings.TrimSuffix(text, "g"), "G")
	unsigned := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(text), "-"), "+")
	var number float64
	if strings.HasPrefix(unsigned, "0x") || strings.HasPrefix(unsigned, "0b") || strings.HasPrefix(unsigned, "0o") {
		integer, ok := new(big.Int).SetString(text, 0)
		if !ok {
			return 0, fmt.Errorf("invalid float literal %s", lexeme)
		}
		exact := new(big.Rat).SetInt(integer)
		if format == 32 {
			v, _ := exact.Float32()
			number = float64(v)
		} else {
			number, _ = exact.Float64()
		}
	} else {
		var err error
		number, err = strconv.ParseFloat(text, int(format))
		if err != nil {
			return 0, fmt.Errorf("float literal %s exceeds the finite range of float%d", lexeme, format)
		}
	}
	if math.IsInf(number, 0) || math.IsNaN(number) {
		return 0, fmt.Errorf("float literal %s exceeds the finite range of float%d", lexeme, format)
	}
	if number == 0 && strings.HasPrefix(text, "-") {
		number = math.Copysign(0, -1)
	}
	if format == 32 {
		return uint64(math.Float32bits(float32(number))), nil
	}
	return math.Float64bits(number), nil
}

// floatLiteralText is a float literal without separators and the g suffix.
// Rules: rules/foundations/lexical_structure.md — float literals.
func floatLiteralText(lexeme string) string {
	text := strings.ReplaceAll(lexeme, "_", "")
	return strings.TrimSuffix(strings.TrimSuffix(text, "g"), "G")
}

// wideFloatBias is the exponent bias of the two formats with a 15-bit exponent.
const wideFloatBias = 16383

// WideFloatLiteralBits rounds a literal once into C's 80-bit or 128-bit
// `long double`, with ties to even, and returns the upper and lower 64 bits of
// its pattern. The 80-bit form stores the leading one of its significand.
// Rules: rules/platform/ffi.md — § 5;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 12–19.
func WideFloatLiteralBits(lexeme string, format uint16) (high, low uint64, err error) {
	if format != 80 && format != 128 {
		return 0, 0, fmt.Errorf("float literal %s has no 80-bit or 128-bit format", lexeme)
	}
	if err := CheckFloatLiteral(lexeme, format); err != nil {
		return 0, 0, err
	}
	text := floatLiteralText(lexeme)
	// The estimate bounds the exponent before an exact value is built.
	estimate, _, err := big.ParseFloat(text, 0, 64, big.ToNearestEven)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid float literal %s", lexeme)
	}
	value := new(big.Rat)
	if estimate.Sign() != 0 && estimate.MantExp(nil) > -wideFloatBias-128 {
		if _, ok := value.SetString(text); !ok {
			return 0, 0, fmt.Errorf("invalid float literal %s", lexeme)
		}
	}
	high, low, ok := WideFloatBits(value, format)
	if !ok {
		return 0, 0, fmt.Errorf("float literal %s exceeds the finite range of float%d", lexeme, format)
	}
	if strings.HasPrefix(text, "-") {
		high |= wideFloatSign(format)
	}
	return high, low, nil
}

// wideFloatSign is the sign bit in the upper 64 bits of a pattern.
// Rules: rules/platform/ffi.md — § 5.
func wideFloatSign(format uint16) uint64 {
	if format == 80 {
		return 1 << 15
	}
	return 1 << 63
}

// WideFloatBits rounds an exact value to the nearest 80-bit or 128-bit value,
// ties to even. ok is false when the result is beyond the finite range.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13–19.
func WideFloatBits(value *big.Rat, format uint16) (high, low uint64, ok bool) {
	precision := 113
	if format == 80 {
		precision = 64
	}
	pattern := new(big.Int)
	if value.Sign() != 0 {
		numerator, denominator := new(big.Int).Abs(value.Num()), new(big.Int).Set(value.Denom())
		exponent := numerator.BitLen() - denominator.BitLen()
		// The significand is an integer in units of 2^unit; a subnormal keeps
		// the smallest unit.
		round := func(unit int) *big.Int {
			top, bottom := new(big.Int).Set(numerator), new(big.Int).Set(denominator)
			if unit < 0 {
				top.Lsh(top, uint(-unit))
			} else {
				bottom.Lsh(bottom, uint(unit))
			}
			quotient, rest := new(big.Int).QuoRem(top, bottom, new(big.Int))
			switch rest.Lsh(rest, 1).Cmp(bottom) {
			case 1:
				quotient.Add(quotient, big.NewInt(1))
			case 0:
				if quotient.Bit(0) == 1 {
					quotient.Add(quotient, big.NewInt(1))
				}
			}
			return quotient
		}
		// BitLen differences leave the exponent at most one too high.
		if scaled := new(big.Rat).Mul(new(big.Rat).Abs(value), powerOfTwo(-exponent)); scaled.Cmp(big.NewRat(1, 1)) < 0 {
			exponent--
		}
		unit := max(exponent, 1-wideFloatBias) - (precision - 1)
		significand := round(unit)
		if significand.BitLen() > precision {
			significand.Rsh(significand, 1)
			unit++
		}
		biased := 0
		if significand.BitLen() == precision {
			biased = unit + precision - 1 + wideFloatBias
		}
		if biased >= 2*wideFloatBias+1 {
			return 0, 0, false
		}
		stored := uint(precision)
		if format == 128 {
			stored--
			significand.SetBit(significand, precision-1, 0)
		}
		pattern.Or(significand, new(big.Int).Lsh(big.NewInt(int64(biased)), stored))
	}
	low = new(big.Int).And(pattern, new(big.Int).SetUint64(^uint64(0))).Uint64()
	high = new(big.Int).Rsh(pattern, 64).Uint64()
	if value.Sign() < 0 {
		high |= wideFloatSign(format)
	}
	return high, low, true
}

// powerOfTwo is 2^exponent exactly.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — § 13.
func powerOfTwo(exponent int) *big.Rat {
	if exponent < 0 {
		return new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Lsh(big.NewInt(1), uint(-exponent)))
	}
	return new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), uint(exponent)))
}

// WideFloatExact reports whether a value is a finite 80-bit or 128-bit value.
// Rules: rules/types/types.md — § 25(5).
func WideFloatExact(value *big.Rat, format uint16) bool {
	rounded, ok := RoundWideFloat(value, format)
	return ok && rounded.Cmp(value) == 0
}

// RoundWideFloat is the nearest finite 80-bit or 128-bit value, ties to even.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13–19.
func RoundWideFloat(value *big.Rat, format uint16) (*big.Rat, bool) {
	high, low, ok := WideFloatBits(value, format)
	if !ok {
		return nil, false
	}
	precision, stored := 64, uint(64)
	if format == 128 {
		precision, stored = 113, 112
	}
	pattern := new(big.Int).Or(new(big.Int).Lsh(new(big.Int).SetUint64(high&^wideFloatSign(format)), 64), new(big.Int).SetUint64(low))
	biased := int(new(big.Int).Rsh(pattern, stored).Int64())
	significand := new(big.Int).Sub(pattern, new(big.Int).Lsh(big.NewInt(int64(biased)), stored))
	if biased == 0 {
		biased = 1
	} else if format == 128 {
		significand.SetBit(significand, precision-1, 1)
	}
	rounded := new(big.Rat).Mul(new(big.Rat).SetInt(significand), powerOfTwo(biased-wideFloatBias-precision+1))
	if value.Sign() < 0 {
		rounded.Neg(rounded)
	}
	return rounded, true
}

// CheckFloatLiteral reports a literal beyond the finite range of a binary
// format, including the 80-bit and 128-bit forms of C's `long double`, which
// share a 15-bit exponent. WideFloatLiteralBits gives their patterns.
// Rules: rules/platform/ffi.md — § 5; rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 12–19.
func CheckFloatLiteral(lexeme string, format uint16) error {
	precision := map[uint16]uint{80: 64, 128: 113}[format]
	if precision == 0 {
		_, err := FloatLiteralBits(lexeme, format)
		return err
	}
	number, _, err := big.ParseFloat(floatLiteralText(lexeme), 0, precision, big.ToNearestEven)
	if err != nil || number.IsInf() || number.MantExp(nil) > 16384 {
		return fmt.Errorf("float literal %s exceeds the finite range of float%d", lexeme, format)
	}
	return nil
}
