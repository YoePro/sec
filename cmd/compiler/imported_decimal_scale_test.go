package main

import "testing"

// TestImportedDecimalScaleRunsNatively runs MD-049 T48, T49, T51 and T52: the
// scale of an imported bound survives the module boundary, a type argument
// keeps its fixed scale, and extreme scales default to their compact pair.
// Rules: rules/types/contracts.md — § 16; rules/types/default_values.md — § 65A.
func TestImportedDecimalScaleRunsNatively(t *testing.T) {
	if err := runNativeProgram(t, "../../testdata/build/native/imported_decimal_scale/main.sec"); err != nil {
		t.Fatalf("imported_decimal_scale: status = %v, want 0 (another status names the failing case)", err)
	}
}
