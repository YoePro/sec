package main

import (
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestDecimalCoreMembersMaterializeNoString checks that the core-member
// matrix (every RoundingMode, the integral members and the decimal128
// parity surface) lowers to Sec MLIR without materializing any string: the
// members never call ToString spontaneously (P21 § 37). The values themselves
// run natively in TestDecimalValuesRunNatively.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — § 37.
func TestDecimalCoreMembersMaterializeNoString(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", "../../testdata/build/native/decimal_core_matrix.sec", "-o", "-")
	if code != 0 {
		t.Fatalf("emit-sec-mlir exited %d: %s", code, stderr)
	}
	for _, want := range []string{`"sec.decimal.round_to"`, `"sec.decimal.integral"`, `"sec.decimal.abs"`, `"sec.decimal.normalize"`, `!sec.decimal128`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("core matrix lacks %s", want)
		}
	}
	for _, forbidden := range []string{"!sec.string", "sec.string.", "ToString"} {
		if strings.Contains(stdout, forbidden) {
			t.Errorf("core members materialize a string: found %q", forbidden)
		}
	}
}
