package semantic

import (
	"strings"
	"testing"
)

// On a 32-bit plan the target-sized int and uint are 32 bits, so their
// conversion into decimal is exact and needs no PrecisionLoss check
// (types.md § 25.3). The Semantic IR verifier reads the module plan's width
// for them, rather than assuming 64 bits, and still rejects the unchecked
// form once the plan says 64 bits.
// Rules: rules/types/types.md — § 25.3; rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 28, 39.
func TestDecimalConvertOfTargetSizedIntegerUsesPlanWidth(t *testing.T) {
	source := `module main

fn FromUint(v: uint) decimal {
    return decimal(v)
}

fn FromInt(v: int) decimal {
    return decimal(v)
}
`
	_, module, err := buildWithPlan(t, source, 32)
	if err != nil {
		t.Fatal(err)
	}
	if text := Format(module); strings.Count(text, "decimal.convert") != 2 {
		t.Fatalf("want two exact decimal.convert operations:\n%s", text)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("exact 32-bit conversions must verify: %v", err)
	}
	module.PointerWidthBits = 64
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "needs its PrecisionLoss check") {
		t.Fatalf("an unchecked uint conversion on a 64-bit plan must be rejected, got %v", err)
	}
}
