package main

import (
	"bytes"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

const fixedScaleTryTests = `module calc

type Amount decimal scale 2 range 0m..1000m

fn Plain(a: Amount, b: Amount) Amount {
    return a + b
}

test "within range" {
    let a: Amount := 600m
    let b: Amount := 300m
    let sum := try a + b
    testing.Expect(sum == Plain(a, b))
}

test "range violation" {
    let a: Amount := 600m
    let b: Amount := 500m
    let sum := try a + b
    discard sum
}

test "precision first" {
    let a: Amount := 0.01m
    let b: Amount := 0.01m
    let product := try a * b
    discard product
}

test "negation violates" {
    let a: Amount := 5m
    let negated := try -a
    discard negated
}
`

// MD-049 § 15(4): inside try a contract-bearing fixed-scale T op T has two
// failure points on one operator. An intrinsic failure (an inexact product
// off the grid) is ArithmeticError and precedes the contract check; a result
// that fits T's grid but violates its range is ConversionError.Contract, not
// a ContractFailure panic. The test boundary reports both as unexpected
// errors of their own identity.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 12(4), 15(4);
// rules/tooling/testing.md — § 41.
func TestFixedScaleDecimalTryRoutesArithmeticAndContract(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the hosted provider runs linux/amd64 artifacts here")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := writeTestModule(t, map[string]string{"calc_test.sec": fixedScaleTryTests})
	var out bytes.Buffer
	if status := runTestCommand([]string{dir}, &out); status != testExitTestFailure {
		t.Fatalf("status = %d\n%s", status, out.String())
	}
	text := out.String()
	for _, want := range []string{
		`PASS          calc "within range"`,
		`FAIL          calc "range violation"`,
		"calc_test.sec:19:16: unexpected-error: ConversionError.Contract",
		`FAIL          calc "precision first"`,
		"unexpected-error: ArithmeticError.PrecisionExhausted",
		`FAIL          calc "negation violates"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "ContractFailure") || strings.Contains(text, "execution failed") && !strings.Contains(text, "0 execution failed") {
		t.Fatalf("a protected contract check panicked:\n%s", text)
	}
}
