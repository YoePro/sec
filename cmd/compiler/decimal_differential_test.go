package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// Native checked decimal arithmetic agrees with the independent rational
// oracle (testsupport.DecimalOracle) on generated + - * / % operations of
// both coefficient widths: the mathematical value, the selected scale and
// the ArithmeticError variant under try. The operands are runtime
// parameters, so nothing is folded at compile time; the same cases also pass
// the constant engine (TestEvaluateDecimalMatchesIndependentOracle).
// Rules: rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 3, 5, 7;
// rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 16–19.
func TestDecimalArithmeticMatchesOracleNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, width := range []struct {
		bits     int
		typeName string
	}{{64, "decimal"}, {128, "decimal128"}} {
		cases := testsupport.GenerateDecimalOracleCases(int64(width.bits)*104729, 160, width.bits)
		source := filepath.Join(t.TempDir(), "differential.sec")
		if err := os.WriteFile(source, []byte(decimalDifferentialProgram(width.typeName, cases)), 0o600); err != nil {
			t.Fatal(err)
		}
		err := runNativeProgram(t, source)
		if err == nil {
			continue
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() < 1 || exit.ExitCode() > len(cases) {
			t.Fatalf("%s: %v", width.typeName, err)
		}
		test := cases[exit.ExitCode()-1]
		t.Fatalf("%s: %s e-%d %s %s e-%d disagrees with the oracle (%v e-%d, %q)", width.typeName, test.A, test.AScale, test.Op, test.B, test.BScale,
			test.Want.Coefficient, test.Want.Scale, test.Want.Failure)
	}
}

// decimalDifferentialProgram renders the cases as one program that exits 0,
// or with the 1-based index of the first case whose native result differs.
func decimalDifferentialProgram(typeName string, cases []testsupport.DecimalOracleCase) string {
	literal := func(coefficient fmt.Stringer, scale int64) string {
		return fmt.Sprintf("%se%dm", coefficient, -scale)
	}
	codes := map[string]int{"": 0, "DivisionByZero": 1, "PrecisionExhausted": 2, "ScaleOverflow": 3, "Overflow": 4}
	operators := map[string]int{"+": 0, "-": 1, "*": 2, "/": 3, "%": 4}
	var body strings.Builder
	for index, test := range cases {
		want, scale := "0m", int64(0)
		if test.Want.Failure == "" {
			want, scale = literal(test.Want.Coefficient, test.Want.Scale), test.Want.Scale
		}
		fmt.Fprintf(&body, "    if !Check(Apply(%d, %s, %s), %s, %d, %d) {\n        return %d\n    }\n",
			operators[test.Op], literal(test.A, test.AScale), literal(test.B, test.BScale), want, scale, codes[test.Want.Failure], index+1)
	}
	return strings.NewReplacer("T", typeName, "BODY", body.String()).Replace(`module main

fn Apply(op: int, a: T, b: T) Result[T, ArithmeticError] {
    if op == 0 {
        return Ok(try a + b)
    }
    if op == 1 {
        return Ok(try a - b)
    }
    if op == 2 {
        return Ok(try a * b)
    }
    if op == 3 {
        return Ok(try a / b)
    }
    return Ok(try a % b)
}

fn Code(error: ArithmeticError) int {
    if error == ArithmeticError.DivisionByZero {
        return 1
    }
    if error == ArithmeticError.PrecisionExhausted {
        return 2
    }
    if error == ArithmeticError.ScaleOverflow {
        return 3
    }
    if error == ArithmeticError.Overflow {
        return 4
    }
    return 5
}

fn Check(r: Result[T, ArithmeticError], want: T, scale: int32, failure: int) bool {
    match r {
        Ok(value) => {
            return failure == 0 && value == want && value.Scale == scale
        }
        Err(error) => {
            return Code(error) == failure
        }
    }
}

fn main() int {
BODY    return 0
}
`)
}
