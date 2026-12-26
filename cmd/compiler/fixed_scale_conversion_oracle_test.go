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

	"sec/internal/testsupport"
)

// fixedScaleGrids are the target types of the oracle: scale and coefficient
// width, without a range so that only placement and capacity decide.
var fixedScaleGrids = []struct {
	name  string
	scale int
	bits  int
}{{"Cents", 2, 64}, {"Hundreds", -2, 64}, {"Whole", 0, 64}, {"Fine", 30, 128}, {"Coarse", -25, 128}, {"Finest", 60, 128}}

// fixedScaleOutcome is the MD-049 § 15(3) result of placing value on a grid:
// 0 for a value of the type, 1 PrecisionLoss, 2 OutOfRange.
func fixedScaleOutcome(value *big.Rat, scale, bits int) (int, *big.Int) {
	power := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(max(scale, -scale))), nil))
	scaled := new(big.Rat)
	if scale >= 0 {
		scaled.Mul(value, power)
	} else {
		scaled.Quo(value, power)
	}
	if !scaled.IsInt() {
		return 1, nil
	}
	limit := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
	if scaled.Num().Cmp(limit) >= 0 || scaled.Num().Cmp(new(big.Int).Neg(limit)) < 0 {
		return 2, nil
	}
	return 0, scaled.Num()
}

type fixedScaleCase struct {
	source, literal string
	value           *big.Rat // nil for a non-finite float
}

func fixedScaleCases() []fixedScaleCase {
	random := rand.New(rand.NewSource(49))
	var cases []fixedScaleCase
	double := func(v float64) {
		cases = append(cases, fixedScaleCase{"float64", strconv.FormatFloat(v, 'e', -1, 64) + "g", new(big.Rat).SetFloat64(v)})
	}
	single := func(v float32) {
		cases = append(cases, fixedScaleCase{"float32", strconv.FormatFloat(float64(v), 'e', -1, 32) + "g", new(big.Rat).SetFloat64(float64(v))})
	}
	for _, v := range []float64{0, 0.25, 0.125, 0.1, -2.75, 100, -300, 150, 1e10, 1e18, 9.3e18, -9223372036854775808, 9223372036854775807, 1e25, 3e25, 1e30, 1e60, 5e-324, 1.7e308, 0x1p-30, 0x1p-31, 0x1p-60, 0x1p-61, 0x1p100, 0x1p200, 1e22, 1e23, 92233720368547758, 92233720368547760, 921600000000000000000} {
		double(v)
		double(-v)
	}
	for _, v := range []float32{0.5, 0.01, 0.75, 1e10, 1e11, 3e38, 1e-45, 200, -16777216} {
		single(v)
	}
	for range 24 {
		double(math.Ldexp(float64(random.Int63n(1<<20)-1<<19), random.Intn(140)-70))
		double(float64(random.Int63n(1<<40)) * 100)
	}
	integer := func(v *big.Int) {
		cases = append(cases, fixedScaleCase{"int256", v.String(), new(big.Rat).SetInt(v)})
	}
	for _, exponent := range []int64{0, 1, 2, 3, 18, 20, 21, 24, 25, 26, 38, 40, 62, 63, 64, 76} {
		power := new(big.Int).Exp(big.NewInt(10), big.NewInt(exponent), nil)
		integer(power)
		integer(new(big.Int).Neg(power))
		integer(new(big.Int).Add(power, big.NewInt(1)))
	}
	hundredCapacity := new(big.Int).Mul(big.NewInt(math.MaxInt64), big.NewInt(100))
	integer(hundredCapacity)
	integer(new(big.Int).Add(hundredCapacity, big.NewInt(100)))
	integer(new(big.Int).Mul(big.NewInt(math.MinInt64), big.NewInt(100)))
	return cases
}

// TestFixedScaleConversionsMatchOracleNatively checks conversions of binary
// floats and 256-bit integers into fixed-scale decimals of six grids against
// a big.Rat oracle: exact placement first (PrecisionLoss), then the
// coefficient width (OutOfRange), otherwise exactly that value.
// Rules: rules/types/types.md — § 45A(3);
// rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — § 15(3).
func TestFixedScaleConversionsMatchOracleNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	cases := fixedScaleCases()
	const chunk = 60
	for start := 0; start < len(cases); start += chunk {
		part := cases[start:min(start+chunk, len(cases))]
		t.Run(fmt.Sprint(start), func(t *testing.T) {
			t.Parallel()
			var source strings.Builder
			source.WriteString("module main\n\n")
			for _, grid := range fixedScaleGrids {
				carrier := map[int]string{64: "decimal", 128: "decimal128"}[grid.bits]
				fmt.Fprintf(&source, "type %s %s scale %d\n", grid.name, carrier, grid.scale)
				for _, from := range []string{"float64", "float32", "int256"} {
					fmt.Fprintf(&source, `
fn %[1]sOf_%[2]s(v: %[2]s, want: decimal128) int {
    match %[1]sResult_%[2]s(v) {
        Ok(value) => {
            if decimal128(value) != want { return 9 }
            return 0
        }
        Err(ConversionError.PrecisionLoss) => { return 1 }
        Err(ConversionError.OutOfRange) => { return 2 }
        Err(ConversionError.NonFinite) => { return 3 }
        Err(_) => { return 4 }
    }
}

fn %[1]sResult_%[2]s(v: %[2]s) Result[%[1]s, ConversionError] {
    return Ok(try %[1]s(v))
}
`, grid.name, from)
				}
			}
			source.WriteString("\nfn main() int {\n")
			for index, test := range part {
				for _, grid := range fixedScaleGrids {
					code, coefficient := fixedScaleOutcome(test.value, grid.scale, grid.bits)
					want := "0m"
					if code == 0 {
						want = fmt.Sprintf("%se%dm", coefficient, -grid.scale)
					}
					fmt.Fprintf(&source, "    if %sOf_%s(%s, %s) != %d { return %d }\n", grid.name, test.source, test.literal, want, code, index+1)
				}
			}
			source.WriteString("    return 0\n}\n")
			path := filepath.Join(t.TempDir(), "grid.sec")
			if err := os.WriteFile(path, []byte(source.String()), 0o600); err != nil {
				t.Fatal(err)
			}
			err := runNativeProgram(t, path)
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() >= 1 && exit.ExitCode() <= len(part) {
				t.Fatalf("%s %s disagrees with the oracle", part[exit.ExitCode()-1].source, part[exit.ExitCode()-1].literal)
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestUntriedFixedScaleConversionPanics checks that T(value) without try
// reaches the ContractFailure panic for each cause that try would report.
// Rules: rules/types/contracts.md — § 12(2)-(4); rules/types/types.md — § 45A(3).
func TestUntriedFixedScaleConversionPanics(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for name, statement := range map[string]string{
		"valid":           "discard OfDecimal(12.5m)",
		"precision":       "discard OfDecimal(0.001m)",
		"width":           "discard OfDecimal(100000000000000000m)",
		"contract":        "discard OfDecimal(1001m)",
		"float-precision": "discard OfFloat(0.1)",
		"float-width":     "discard OfFloat(1e40)",
		"wide-integer":    "discard OfWide(150)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := filepath.Join(t.TempDir(), "untried.sec")
			program := `module main

type Amount decimal scale 2 range 0..1000
type Hundreds decimal scale -2

fn OfDecimal(v: decimal) Amount { return Amount(v) }
fn OfFloat(v: float64) Amount { return Amount(v) }
fn OfWide(v: int256) Hundreds { return Hundreds(v) }

fn main() int {
    ` + statement + `
    return 0
}
`
			if err := os.WriteFile(source, []byte(program), 0o600); err != nil {
				t.Fatal(err)
			}
			err := runNativeProgram(t, source)
			if name == "valid" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() >= 0 && exit.ExitCode() <= 1 {
				t.Fatalf("status = %v, want the panic endpoint", err)
			}
		})
	}
}
