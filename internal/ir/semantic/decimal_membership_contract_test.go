package semantic

import (
	"strings"
	"testing"
)

// P22-25: a membership contract of a variable-scale named decimal becomes a
// contract.check whose expansion compares the value with every exact member
// through decimal.compare eq, and only named.construct-validated publishes
// the nominal value; without try the violation panics with ContractFailure.
// The try payload needs the core library and runs natively
// (cmd/compiler TestNamedContractConversionRuns).
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14, 23, 25;
// rules/types/contracts.md — §§ 5, 12(2), 13.1.
func TestDecimalMembershipContractCheck(t *testing.T) {
	module, err := analyzedModule(t, `module main

type Cents decimal in [0.25, 0.5, -3]

fn Convert(x: decimal) Cents {
    return Cents(x)
}

fn main() int {
    return 0
}
`, 22)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	encoded, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Deserialize(encoded); err != nil {
		t.Fatalf("round trip: %v", err)
	}
	text := Format(module)
	for _, want := range []string{"contract.check %", "{kind=In,", "named.construct-validated %", ":In:runtime-check:%", "panic reason=ContractFailure"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if got := strings.Count(text, "decimal.compare"); got != 3 {
		t.Fatalf("decimal.compare count = %d, want one per member:\n%s", got, text)
	}
}

// A source of another type needs an intrinsic conversion into the
// variable-scale decimal carrier that this plan does not represent yet; it
// stays an explicit boundary, not an unchecked conversion.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — § 16(4).
func TestDecimalMembershipContractGatesIntrinsicSource(t *testing.T) {
	_, err := analyzedModule(t, `module main

type Cents decimal in [0.25, 0.5]

fn Convert(x: decimal128) Cents {
    return Cents(x)
}

fn main() int {
    return 0
}
`, 22)
	if err == nil || !strings.Contains(err.Error(), "intrinsic conversion from decimal128 to decimal") {
		t.Fatalf("want the intrinsic-conversion boundary, got %v", err)
	}
}

// Fixed-scale decimal contracts go through contract.check too: the plan
// names the fact position (the scale clause has no fact) and the public
// source ordinal of the declaring type, so a child's own range reports
// declaration 0 with its own origin, and named.construct-validated lists
// every fact in order.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 23, 25;
// rules/types/contracts.md — §§ 13.1, 16(4).
func TestFixedScaleDecimalContractChecks(t *testing.T) {
	module, err := analyzedModule(t, `module main

type Price decimal in [2.5, 50] range 0..100 scale 2
type Sub Price range 2..60

fn Add(a: Sub, b: Sub) Sub {
    return a + b
}

fn main() int {
    return 0
}
`, 22)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{
		"contract-origins=[!2#0; !2#1; !3#0]",
		"{kind=In, target=!3, effective=0, declaration=0, origin=!2,",
		"{kind=Range, target=!3, effective=2, declaration=0, origin=!3,",
		"{sequence=[0:In:runtime-check:%", "2:Range:runtime-check:%",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "named.convert %") && strings.Contains(text, ": !3 [") {
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "named.convert") && strings.Contains(line, ": !3 [") {
				t.Fatalf("unchecked runtime named.convert into Sub: %s", line)
			}
		}
	}
}
