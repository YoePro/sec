package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// decimalNativeFixtures names the native decimal fixtures; each exits 42
// when every case agrees with its expected value, scale and error.
var decimalNativeFixtures = []string{"decimal_compare", "decimal_arithmetic", "decimal_division", "decimal_values", "decimal_scale_edges", "decimal_try", "decimal_scale", "decimal_scale_setter", "decimal_fixed_scale", "decimal_core_members", "decimal_conversions", "decimal_fixed_scale_members", "decimal_float_conversions", "decimal_aggregates", "decimal_literals", "decimal_operator_matrix", "decimal_unit_arithmetic", "decimal_core_matrix", "decimal_integer_operands", "decimal_integer_widening", "decimal_conversion_matrix"}

// Exact decimals run natively on their {coefficient, scale} carriers:
// comparison of mathematical values across scales and widths, exact
// addition, subtraction, multiplication (zero products at the greater
// scale) and negation, division with exact quotients kept and inexact ones
// rounded NearestEven at the finest scale (the § 27.2(5) table), truncating
// remainder with large scale distances, decimal128, mutable storage, loops
// and Result payloads, with the selected result scale observable through
// value.Scale; under try a failure becomes the most specific
// ArithmeticError (DivisionByZero, PrecisionExhausted, ScaleOverflow, and
// Overflow for an integer). Each fixture exits 42; another status names the
// failing case.
// Rules: rules/types/types.md — § 12.1; rules/foundations/operators.md — §§ 27-28;
// rules/memory/layout.md — § 19; rules/errors/errorhandling.md — § 3.4.
func TestDecimalValuesRunNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, fixture := range decimalNativeFixtures {
		err := runNativeProgram(t, "../../testdata/build/native/"+fixture+".sec")
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 42 {
			t.Fatalf("%s: status = %v, want 42 (another status names the failing case)", fixture, err)
		}
	}
}

// decimalFailureExpressions are decimal operations without an exact or
// admissible result, or with a runtime zero divisor (operators.md
// §§ 27.3(2), 27.4); without try each reaches the panic endpoint.
var decimalFailureExpressions = map[string]string{
	"precision-exhausted": "Mul(9223372036854775807m, 3m)",
	"scale-overflow":      "Mul(1e-2147483647m, 0.1m)",
	"division-by-zero":    "Div(1m, Zero())",
	"remainder-by-zero":   "Rem(1m, Zero())",
	"whole-part-lost":     "Div(100000000000000000000m, 3m)",
	"minimum-negated":     "Div(-9223372036854775808m, -1m)",
}

// decimalFailureProgram returns a program whose main evaluates expression
// through separate decimal functions.
func decimalFailureProgram(expression string) string {
	return `module main

fn Zero() decimal {
    return 0m
}

fn Mul(a: decimal, b: decimal) decimal {
    return a * b
}

fn Div(a: decimal, b: decimal) decimal {
    return a / b
}

fn Rem(a: decimal, b: decimal) decimal {
    return a % b
}

fn main() int {
    if ` + expression + ` == 1m {
        return 1
    }
    return 0
}
`
}

// A decimal operation without an exact or admissible result, and a runtime
// zero divisor, reach the non-returning panic endpoint (operators.md
// §§ 27.3(2), 27.4): PrecisionExhausted, ScaleOverflow, DivisionByZero and a
// quotient whose whole-number part cannot be kept.
func TestDecimalFailuresReachPanicEndpoint(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for name, expression := range decimalFailureExpressions {
		source := filepath.Join(t.TempDir(), "failure.sec")
		program := decimalFailureProgram(expression)
		if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
			t.Fatal(err)
		}
		err := runNativeProgram(t, source)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() >= 0 && exit.ExitCode() <= 1 {
			t.Fatalf("%s: status = %v, want the panic endpoint", name, err)
		}
	}
}

// MD-049 §§ 12(4)-(5), 15(4): without try a fixed-scale T op T that cannot
// be placed on T's grid panics with its arithmetic failure, and one that
// violates T's range contract panics with ContractFailure; a compound
// assignment fails the same way before its store.
func TestFixedScaleDecimalFailuresReachPanicEndpoint(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for name, statement := range map[string]string{
		"inexact-product":   "discard Mul(Cents(1.25m), Cents(0.50m))",
		"inexact-quotient":  "discard Div(Cents(1.00m), Cents(3.00m))",
		"division-by-zero":  "discard Div(Cents(1.00m), Cents(0.00m))",
		"coefficient-width": "discard Add(Cents(92233720368547758.07m), Cents(0.01m))",
		"range-contract":    "discard Total(Amount(600.00m), Amount(500.00m))",
		"compound-contract": "let mut total := Amount(900.00m)\n    total += Amount(200.00m)\n    discard total",
		// MD-049 § 12(7): an unproven inherited member checks its grid and contracts.
		"member-contract": "discard BandFloor(Band(0.75m))",
		"member-grid":     "discard Up(Cents(92233720368547758.07m))",
	} {
		source := filepath.Join(t.TempDir(), "failure.sec")
		program := `module main

type Cents decimal scale 2
type Amount decimal scale 2 range 0m..1000m
type Band decimal scale 2 range 0.50m..9.50m

fn BandFloor(v: Band) Band {
    return v.Floor()
}

fn Up(v: Cents) Cents {
    return v.Ceiling()
}

fn Add(a: Cents, b: Cents) Cents {
    return a + b
}

fn Mul(a: Cents, b: Cents) Cents {
    return a * b
}

fn Div(a: Cents, b: Cents) Cents {
    return a / b
}

fn Total(a: Amount, b: Amount) Amount {
    return a + b
}

fn main() int {
    ` + statement + `
    return 0
}
`
		if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
			t.Fatal(err)
		}
		err := runNativeProgram(t, source)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() >= 0 && exit.ExitCode() <= 1 {
			t.Fatalf("%s: status = %v, want the panic endpoint", name, err)
		}
	}
}

// The decimal policy (MD-066: nearest-exact scale, nearest-even rounded
// division, truncating remainder, zero divisor, Scale getter and try set)
// is plan-independent: the {i64,i32}/{i128,i32} carriers do not depend on the
// pointer width. Every native decimal fixture therefore also lowers to LLVM
// for a 32-bit plan, with the same {i64,i32} carrier and checked decimal
// arithmetic as on a 64-bit plan.
// Rules: rules/memory/layout.md — § 19; rules/types/types.md — "Decimal scale";
// rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 13, 16–17, 21–22.
func TestDecimalFixturesLowerForThirtyTwoBitPlan(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for _, fixture := range decimalNativeFixtures {
		output, diagnosis, code := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/build/native/"+fixture+".sec", "--target", "linux-armv7", "-o", "-")
		if code != 0 {
			t.Fatalf("%s: emit-llvm for linux-armv7 failed with %d: %s", fixture, code, diagnosis)
		}
		if !strings.Contains(output, `target triple = "armv7`) || !strings.Contains(output, "{ i64, i32 }") {
			t.Fatalf("%s: 32-bit LLVM output lacks the armv7 triple or the {i64,i32} decimal carrier:\n%.2000s", fixture, output)
		}
	}
}
