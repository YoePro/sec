package main

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"sec/internal/sema/constant"
	"sec/internal/testsupport"
)

// floatOracleModes pairs each core RoundingMode case with big.Float's mode.
var floatOracleModes = []struct {
	name string
	mode big.RoundingMode
}{
	{"NearestEven", big.ToNearestEven}, {"NearestAwayFromZero", big.ToNearestAway}, {"TowardZero", big.ToZero},
	{"AwayFromZero", big.AwayFromZero}, {"Ceil", big.ToPositiveInf}, {"Floor", big.ToNegativeInf},
}

// roundRationalToBinary is the reference rounding of an exact rational to
// an IEEE binary format with precision bits and normal exponents
// [emin, emax]: one rounding by mode at the precision that remains at the
// value's binary exponent, so subnormals lose bits. It is independent of the
// lowering's integer algorithm and of any host float arithmetic. ok is false
// when the rounded value is beyond the finite range.
func roundRationalToBinary(value *big.Rat, precision, emin, emax int, mode big.RoundingMode) (*big.Float, bool) {
	if value.Sign() == 0 {
		return new(big.Float), true
	}
	floor := new(big.Float).SetPrec(4096).SetMode(big.ToZero).SetRat(new(big.Rat).Abs(value))
	exponent := floor.MantExp(nil) - 1
	bits := precision
	if exponent < emin {
		bits = precision - (emin - exponent)
	}
	least := new(big.Float).SetMantExp(big.NewFloat(1), emin-precision+1)
	if bits <= 0 {
		// Below the least subnormal: zero or the least subnormal.
		half := new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Lsh(big.NewInt(1), uint(precision-emin)))
		magnitude := new(big.Rat).Abs(value)
		negative := value.Sign() < 0
		var up bool
		switch mode {
		case big.ToNearestEven:
			up = magnitude.Cmp(half) > 0
		case big.ToNearestAway:
			up = magnitude.Cmp(half) >= 0
		case big.ToZero:
			up = false
		case big.AwayFromZero:
			up = true
		case big.ToPositiveInf:
			up = !negative
		case big.ToNegativeInf:
			up = negative
		}
		result := new(big.Float)
		if up {
			result.Set(least)
		}
		if negative {
			result.Neg(result)
		}
		return result, true
	}
	result := new(big.Float).SetPrec(uint(bits)).SetMode(mode).SetRat(value)
	limit := new(big.Float).SetMantExp(big.NewFloat(1), emax+1)
	if new(big.Float).Abs(result).Cmp(limit) >= 0 {
		return nil, false
	}
	return result, true
}

// Native ToFloat32/ToFloat64 of decimal128 values agree with the reference
// rounding in every RoundingMode, across normal, subnormal, underflowing and
// overflowing magnitudes. Native decimal(float64) agrees with the constant
// engine's NearestDecimal: the same value and scale, or PrecisionLoss
// (lowering v17 § 11: constant folding against runtime behaviour).
// Rules: rules/library/core-library.md — § 10.6(2); rules/types/types.md — § 25;
// rules/mlir/lowering-versions/sec_mlir_lowering_v17.md — §§ 6, 11;
// rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 20, 23, 30.
func TestDecimalFloatConversionsMatchOracleNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	random := rand.New(rand.NewSource(20261217))
	var body strings.Builder
	var labels []string
	check := func(label, line string) {
		labels = append(labels, label)
		fmt.Fprintf(&body, "    if %s {\n        return %d\n    }\n", line, len(labels))
	}
	formats := []struct {
		name                         string
		precision, emin, emax, width int
		scales                       []int64
	}{
		{"Float64", 53, -1022, 1023, 64, []int64{-320, -310, -300, -20, 0, 5, 17, 300, 320, 330, 345, 360, 380}},
		{"Float32", 24, -126, 127, 32, []int64{-40, -38, -10, 0, 3, 9, 38, 45, 50, 60, 80, 90}},
	}
	for _, format := range formats {
		for index := 0; index < 70; index++ {
			coefficient := new(big.Int).Rand(random, new(big.Int).Lsh(big.NewInt(1), uint(1+random.Intn(126))))
			if random.Intn(2) == 0 {
				coefficient.Neg(coefficient)
			}
			scale := format.scales[random.Intn(len(format.scales))] + int64(random.Intn(9)) - 4
			value := new(big.Rat).SetInt(coefficient)
			power := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(abs64(scale)), nil))
			if scale > 0 {
				value.Quo(value, power)
			} else {
				value.Mul(value, power)
			}
			mode := floatOracleModes[random.Intn(len(floatOracleModes))]
			literal := fmt.Sprintf("%se%dm", coefficient, -scale)
			call := fmt.Sprintf("To%s(%s, RoundingMode.%s)", format.name, literal, mode.name)
			label := fmt.Sprintf("%s by %s", call, mode.name)
			rounded, ok := roundRationalToBinary(value, format.precision, format.emin, format.emax, mode.mode)
			if !ok {
				check(label+" -> OutOfRange", fmt.Sprintf("Out%s(%s) != 1", format.name, call))
				continue
			}
			float, _ := rounded.Float64()
			text := strconv.FormatFloat(float, 'g', -1, format.width)
			if !strings.ContainsAny(text, ".e") {
				text += ".0"
			}
			check(label+" -> "+text, fmt.Sprintf("!Is%s(%s, %s)", format.name, call, text))
		}
	}
	for index := 0; index < 80; index++ {
		bits := random.Uint64()
		switch index % 4 {
		case 0: // values near 1
			bits = bits&0x800FFFFFFFFFFFFF | uint64(1023-30+random.Intn(60))<<52
		case 1: // short significands are exact more often
			bits &^= (1 << uint(30+random.Intn(22))) - 1
			bits = bits&0x800FFFFFFFFFFFFF | uint64(1023-60+random.Intn(120))<<52
		}
		value := math.Float64frombits(bits)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		text := strconv.FormatFloat(value, 'g', -1, 64)
		if !strings.ContainsAny(text, ".e") {
			text += ".0"
		}
		exact := new(big.Rat)
		new(big.Float).SetFloat64(value).Rat(exact)
		coefficient, scale, projected, ok := constant.NearestDecimal(exact, 128)
		label := "decimal128(" + text + ")"
		if !ok || projected {
			check(label+" -> PrecisionLoss", fmt.Sprintf("Lost(%s) != 2", text))
			continue
		}
		check(fmt.Sprintf("%s -> %se%d", label, coefficient, -scale),
			fmt.Sprintf("!Decimal(%s, %se%dm, %d)", text, coefficient, -scale, scale))
	}
	program := `module main

fn ToFloat64(v: decimal128, mode: RoundingMode) Result[float64, ConversionError] {
    return v.ToFloat64(mode)
}

fn ToFloat32(v: decimal128, mode: RoundingMode) Result[float32, ConversionError] {
    return v.ToFloat32(mode)
}

fn IsFloat64(r: Result[float64, ConversionError], want: float64) bool {
    match r {
        Ok(value) => {
            return value == want
        }
        Err(error) => {
            discard error
            return false
        }
    }
}

fn IsFloat32(r: Result[float32, ConversionError], want: float32) bool {
    match r {
        Ok(value) => {
            return value == want
        }
        Err(error) => {
            discard error
            return false
        }
    }
}

fn Code(error: ConversionError) int {
    match error {
        ConversionError.OutOfRange => {
            return 1
        }
        ConversionError.PrecisionLoss => {
            return 2
        }
        _ => {
            return 3
        }
    }
}

fn OutFloat64(r: Result[float64, ConversionError]) int {
    match r {
        Ok(value) => {
            discard value
            return 0
        }
        Err(error) => {
            return Code(error)
        }
    }
}

fn OutFloat32(r: Result[float32, ConversionError]) int {
    match r {
        Ok(value) => {
            discard value
            return 0
        }
        Err(error) => {
            return Code(error)
        }
    }
}

fn FromFloat(v: float64) Result[decimal128, ConversionError] {
    return Ok(try decimal128(v))
}

fn Decimal(v: float64, want: decimal128, scale: int32) bool {
    match FromFloat(v) {
        Ok(value) => {
            return value == want && value.Scale == scale
        }
        Err(error) => {
            discard error
            return false
        }
    }
}

fn Lost(v: float64) int {
    match FromFloat(v) {
        Ok(value) => {
            discard value
            return 0
        }
        Err(error) => {
            return Code(error)
        }
    }
}

fn main() int {
` + body.String() + "    return 0\n}\n"
	source := filepath.Join(t.TempDir(), "float_differential.sec")
	if err := os.WriteFile(source, []byte(program), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runNativeProgram(t, source)
	if err == nil {
		return
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() < 1 || exit.ExitCode() > len(labels) {
		t.Fatalf("%v", err)
	}
	t.Fatalf("case %d disagrees with the oracle: %s", exit.ExitCode(), labels[exit.ExitCode()-1])
}

func abs64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}
