package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"sec/internal/testsupport"
)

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
	for _, fixture := range []string{"decimal_compare", "decimal_arithmetic", "decimal_division", "decimal_values", "decimal_scale_edges", "decimal_try", "decimal_scale", "decimal_scale_setter", "decimal_fixed_scale"} {
		err := runNativeProgram(t, "../../testdata/build/native/"+fixture+".sec")
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 42 {
			t.Fatalf("%s: status = %v, want 42 (another status names the failing case)", fixture, err)
		}
	}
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
	for name, expression := range map[string]string{
		"precision-exhausted": "Mul(9223372036854775807m, 3m)",
		"scale-overflow":      "Mul(1e-2147483647m, 0.1m)",
		"division-by-zero":    "Div(1m, Zero())",
		"remainder-by-zero":   "Rem(1m, Zero())",
		"whole-part-lost":     "Div(100000000000000000000m, 3m)",
		"minimum-negated":     "Div(-9223372036854775808m, -1m)",
	} {
		source := filepath.Join(t.TempDir(), "failure.sec")
		program := `module main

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
	} {
		source := filepath.Join(t.TempDir(), "failure.sec")
		program := `module main

type Cents decimal scale 2
type Amount decimal scale 2 range 0m..1000m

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
