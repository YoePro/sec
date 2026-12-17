package main

import (
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// decimalConversionInteger is one active integer type of the conversion
// matrix with its value range on the host plan.
type decimalConversionInteger struct {
	name   string
	bits   int
	signed bool
}

// decimalConversionIntegers lists every active integer width (types.md
// § 4), the target-sized int/uint at the plan's wordBits.
func decimalConversionIntegers(wordBits int) []decimalConversionInteger {
	return []decimalConversionInteger{
		{"int8", 8, true}, {"int16", 16, true}, {"int32", 32, true}, {"int64", 64, true}, {"int", wordBits, true},
		{"int128", 128, true}, {"int256", 256, true},
		{"uint8", 8, false}, {"uint16", 16, false}, {"uint32", 32, false}, {"uint64", 64, false}, {"uint", wordBits, false},
		{"uint128", 128, false}, {"uint256", 256, false},
	}
}

// decimalConversionModes pairs each source RoundingMode case with its
// reference rounding; "" is the exact conversion T(value).
var decimalConversionModes = []string{"", "NearestEven", "NearestAwayFromZero", "TowardZero", "AwayFromZero", "Ceil", "Floor"}

// decimalConversionCase is one conversion with its oracle outcome. code is
// 0 for success, 1 for OutOfRange and 2 for PrecisionLoss.
type decimalConversionCase struct {
	call string
	want string
	code int
}

func (t decimalConversionInteger) bounds() (*big.Int, *big.Int) {
	if !t.signed {
		return new(big.Int), new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(t.bits)), big.NewInt(1))
	}
	high := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(t.bits-1)), big.NewInt(1))
	return new(big.Int).Neg(new(big.Int).Add(high, big.NewInt(1))), high
}

// exactIntoDecimal reports whether every value of t is exact in a decimal
// coefficient of coefficientBits, so the conversion has no failure.
func (t decimalConversionInteger) exactIntoDecimal(coefficientBits int) bool {
	if t.signed {
		return t.bits <= coefficientBits
	}
	return t.bits < coefficientBits
}

// fitsCoefficient reports whether c is a signed coefficient of bits.
func fitsCoefficient(c *big.Int, bits int) bool {
	limit := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
	return c.Cmp(new(big.Int).Neg(limit)) >= 0 && c.Cmp(limit) < 0
}

var bigTen = big.NewInt(10)

// oracleIntegerToDecimal is the exact decimal of v (types.md § 25): the
// representation at the scale closest to 0, so a value too wide for the
// coefficient trades trailing zeros for a negative scale; PrecisionLoss
// when even the minimal coefficient does not fit.
func oracleIntegerToDecimal(v *big.Int, bits int) (*big.Int, int64, bool) {
	c, scale := new(big.Int).Set(v), int64(0)
	for !fitsCoefficient(c, bits) {
		q, r := new(big.Int).QuoRem(c, bigTen, new(big.Int))
		if r.Sign() != 0 {
			return nil, 0, false
		}
		c, scale = q, scale-1
	}
	return c, scale, true
}

// oracleDecimalToInteger rounds c·10^-scale once by mode ("" is exact) and
// checks the range [low, high]: OutOfRange first, then PrecisionLoss for an
// exact conversion of a fractional value (units.md § 30, MD-047).
func oracleDecimalToInteger(c *big.Int, scale int64, mode string, low, high *big.Int) (*big.Int, int) {
	value := new(big.Rat).SetInt(c)
	power := new(big.Int).Exp(bigTen, big.NewInt(abs64(scale)), nil)
	if scale > 0 {
		value.Quo(value, new(big.Rat).SetInt(power))
	} else {
		value.Mul(value, new(big.Rat).SetInt(power))
	}
	truncated := new(big.Int).Quo(value.Num(), value.Denom())
	fraction := new(big.Rat).Sub(value, new(big.Rat).SetInt(truncated))
	var rounded *big.Int
	if mode == "" || fraction.Sign() == 0 {
		rounded = truncated
	} else {
		twice := new(big.Rat).Mul(new(big.Rat).Abs(fraction), big.NewRat(2, 1)).Cmp(big.NewRat(1, 1))
		negative := value.Sign() < 0
		var away bool
		switch mode {
		case "NearestEven":
			away = twice > 0 || twice == 0 && truncated.Bit(0) == 1
		case "NearestAwayFromZero":
			away = twice >= 0
		case "TowardZero":
			away = false
		case "AwayFromZero":
			away = true
		case "Ceil":
			away = !negative
		case "Floor":
			away = negative
		}
		rounded = new(big.Int).Set(truncated)
		if away && negative {
			rounded.Sub(rounded, big.NewInt(1))
		} else if away {
			rounded.Add(rounded, big.NewInt(1))
		}
	}
	if rounded.Cmp(low) < 0 || rounded.Cmp(high) > 0 {
		return nil, 1
	}
	if mode == "" && fraction.Sign() != 0 {
		return nil, 2
	}
	return rounded, 0
}

// decimalLiteral spells c·10^-scale as a decimal literal.
func decimalLiteral(c *big.Int, scale int64) string {
	return fmt.Sprintf("%se%dm", c, -scale)
}

// leadingDigits keeps the most significant digits of v that fit a
// coefficient of bits, returning the coefficient and its (negative) scale.
func leadingDigits(v *big.Int, bits int) (*big.Int, int64) {
	c, scale := new(big.Int).Set(v), int64(0)
	for !fitsCoefficient(c, bits) {
		c.Quo(c, bigTen)
		scale--
	}
	return c, scale
}

// decimalConversionCases generates the matrix for one decimal width:
// integer→decimal at every width's extrema, powers of ten and random
// values; decimal→integer by every mode at the range boundaries (exact,
// just inside, just outside, ties of both signs) and at random values.
func decimalConversionCases(bits, wordBits int, seed int64) []decimalConversionCase {
	random := rand.New(rand.NewSource(seed))
	var cases []decimalConversionCase
	for _, integer := range decimalConversionIntegers(wordBits) {
		low, high := integer.bounds()
		values := []*big.Int{low, high, big.NewInt(0), big.NewInt(1), new(big.Int).Sub(high, big.NewInt(1))}
		if integer.signed {
			values = append(values, big.NewInt(-1), new(big.Int).Add(low, big.NewInt(1)))
		}
		for _, digits := range []int64{18, 19, 38, 39, 60, 76} {
			power := new(big.Int).Exp(bigTen, big.NewInt(digits), nil)
			if power.Cmp(high) <= 0 {
				values = append(values, power, new(big.Int).Mul(new(big.Int).Quo(high, power), power))
			}
		}
		for range 3 {
			v := new(big.Int).Rand(random, new(big.Int).Add(new(big.Int).Sub(high, low), big.NewInt(1)))
			values = append(values, v.Add(v, low))
		}
		for _, v := range values {
			c, scale, ok := oracleIntegerToDecimal(v, bits)
			test := decimalConversionCase{call: fmt.Sprintf("To_%s(%s)", integer.name, v), want: "0m", code: 2}
			if ok {
				test.want, test.code = decimalLiteral(c, scale), 0
			}
			cases = append(cases, test)
		}
		// decimal → integer: values around both range ends and ties. A
		// value with every mode exercises rounding; the others take the
		// exact form and one rotating mode, which keeps the programs small.
		type decimalValue struct {
			c     *big.Int
			scale int64
			every bool
		}
		var inputs []decimalValue
		for _, end := range []*big.Int{low, high} {
			c, scale := leadingDigits(end, bits)
			inputs = append(inputs, decimalValue{c, scale, false}, decimalValue{new(big.Int).Add(c, big.NewInt(1)), scale, false},
				decimalValue{new(big.Int).Sub(c, big.NewInt(1)), scale, false})
			if scale == 0 {
				// end ± 0.5 (all modes) and end ± 0.4 at scale 1 when they fit.
				for _, delta := range []int64{5, -5, 4, -4} {
					tenths := new(big.Int).Add(new(big.Int).Mul(end, bigTen), big.NewInt(delta))
					if fitsCoefficient(tenths, bits) {
						inputs = append(inputs, decimalValue{tenths, 1, delta == 5 || delta == -5})
					}
				}
			}
		}
		every := integer.name == "int8" || integer.name == "uint8" || integer.bits == 256
		for _, tie := range []int64{25, -25, 35, -35, 5, -5, 24, -26} {
			inputs = append(inputs, decimalValue{big.NewInt(tie), 1, every})
		}
		inputs = append(inputs, decimalValue{big.NewInt(0), 7, false}, decimalValue{big.NewInt(-1), 40, false}, decimalValue{big.NewInt(3), -2, false})
		limit := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
		for range 2 {
			c := new(big.Int).Rand(random, new(big.Int).Lsh(limit, 1))
			inputs = append(inputs, decimalValue{c.Sub(c, limit), int64(random.Intn(50) - 30), false})
		}
		for index, input := range inputs {
			if !fitsCoefficient(input.c, bits) {
				continue
			}
			for modeIndex, mode := range decimalConversionModes {
				if !input.every && modeIndex != 0 && modeIndex != 1+index%6 {
					continue
				}
				value, code := oracleDecimalToInteger(input.c, input.scale, mode, low, high)
				test := decimalConversionCase{call: fmt.Sprintf("From_%s_%d(%s)", integer.name, modeIndex, decimalLiteral(input.c, input.scale)), want: "0", code: code}
				if code == 0 {
					test.want = value.String()
				}
				cases = append(cases, test)
			}
		}
	}
	return cases
}

// decimalConversionProgram renders the functions for every width and the
// checks of one chunk of cases; it exits 0, or with the 1-based index in
// the chunk of the first case whose native result differs from the oracle.
func decimalConversionProgram(typeName string, bits, wordBits int, cases []decimalConversionCase) string {
	var program strings.Builder
	fmt.Fprintf(&program, "module main\n\n")
	program.WriteString(`fn ErrorCode(error: ConversionError) int {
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

`)
	fmt.Fprintf(&program, `fn IsDecimal(r: Result[%[1]s, ConversionError], want: %[1]s, scale: int32, code: int) bool {
    match r {
        Ok(value) => {
            return code == 0 && value == want && value.Scale == scale
        }
        Err(error) => {
            return ErrorCode(error) == code
        }
    }
}

`, typeName)
	used := map[string]bool{}
	for _, test := range cases {
		used[test.call[:strings.Index(test.call, "(")]] = true
	}
	for _, integer := range decimalConversionIntegers(wordBits) {
		if name := "To_" + integer.name; used[name] {
			conversion := fmt.Sprintf("Ok(try %s(v))", typeName)
			if integer.exactIntoDecimal(bits) {
				conversion = fmt.Sprintf("Ok(%s(v))", typeName)
			}
			fmt.Fprintf(&program, "fn %s(v: %s) Result[%s, ConversionError] {\n    return %s\n}\n\n", name, integer.name, typeName, conversion)
		}
		fmt.Fprintf(&program, `fn Is_%[1]s(r: Result[%[1]s, ConversionError], want: %[1]s, code: int) bool {
    match r {
        Ok(value) => {
            return code == 0 && value == want
        }
        Err(error) => {
            return ErrorCode(error) == code
        }
    }
}

`, integer.name)
		for modeIndex, mode := range decimalConversionModes {
			name := fmt.Sprintf("From_%s_%d", integer.name, modeIndex)
			if !used[name] {
				continue
			}
			argument := ""
			if mode != "" {
				argument = ", RoundingMode." + mode
			}
			fmt.Fprintf(&program, "fn %s(v: %s) Result[%s, ConversionError] {\n    return Ok(try %s(v%s))\n}\n\n", name, typeName, integer.name, integer.name, argument)
		}
	}
	program.WriteString("fn main() int {\n")
	for index, test := range cases {
		var check string
		if strings.HasPrefix(test.call, "To_") {
			scale := "0"
			if test.code == 0 {
				scale = fmt.Sprint(-mustExponent(test.want))
			}
			check = fmt.Sprintf("IsDecimal(%s, %s, %s, %d)", test.call, test.want, scale, test.code)
		} else {
			integer := strings.Join(strings.Split(test.call[len("From_"):strings.Index(test.call, "(")], "_")[:1], "")
			check = fmt.Sprintf("Is_%s(%s, %s, %d)", integer, test.call, test.want, test.code)
		}
		fmt.Fprintf(&program, "    if !%s {\n        return %d\n    }\n", check, index+1)
	}
	program.WriteString("    return 0\n}\n")
	return program.String()
}

// mustExponent reads the exponent of a literal written by decimalLiteral.
func mustExponent(literal string) int64 {
	var exponent int64
	fmt.Sscanf(literal[strings.LastIndex(literal, "e")+1:len(literal)-1], "%d", &exponent)
	return exponent
}

// TestDecimalIntegerConversionsMatchOracleNatively runs the P21 § 38
// conversion matrix natively against an independent big.Rat oracle: every
// active integer width (8 to 256 bits, signed and unsigned, int/uint) into
// decimal and decimal128 at its extrema, powers of ten and random values
// (exact value at the scale closest to 0, PrecisionLoss otherwise); and
// decimal/decimal128 into every width, exact and by each RoundingMode, at
// the range ends, just outside them, on half ties of both signs and at
// random values (one rounding of the exact value, OutOfRange before
// PrecisionLoss, types.md § 25.3, units.md § 30).
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 23, 38;
// rules/types/types.md — § 25.3; rules/types/units.md — § 30.
func TestDecimalIntegerConversionsMatchOracleNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, width := range []struct {
		bits     int
		typeName string
	}{{64, "decimal"}, {128, "decimal128"}} {
		cases := decimalConversionCases(width.bits, 64, int64(width.bits)*7919)
		for start := 0; start < len(cases); start += 250 {
			chunk := cases[start:min(start+250, len(cases))]
			source := filepath.Join(t.TempDir(), "conversions.sec")
			if err := os.WriteFile(source, []byte(decimalConversionProgram(width.typeName, width.bits, 64, chunk)), 0o600); err != nil {
				t.Fatal(err)
			}
			err := runNativeProgram(t, source)
			if err == nil {
				continue
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() < 1 || exit.ExitCode() > len(chunk) {
				t.Fatalf("%s: %v", width.typeName, err)
			}
			test := chunk[exit.ExitCode()-1]
			t.Fatalf("%s: %s disagrees with the oracle (want %s, code %d)", width.typeName, test.call, test.want, test.code)
		}
	}
}
