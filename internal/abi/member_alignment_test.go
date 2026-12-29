package abi_test

import (
	"strings"
	"testing"

	"sec/internal/abi"
)

// The Arm conventions place a value by the alignment of its members. A struct's
// own minAlign does not make it start at an even register, but one on a member
// or on a member's type does; clang passes `[2 x i64]` and `i128` for the two.
// Rules: rules/platform/abi.md — § 15; rules/platform/ffi.md — § 23.
func TestArmArgumentsArePlacedByTheirMembers(t *testing.T) {
	raised := alignedType("Raised", 16, typeI64)
	for _, test := range []struct {
		target string
		value  cType
		widths []uint64
	}{
		{"linux-arm64", raised, []uint64{64, 64}},
		{"linux-arm64", structType("Around", raised), []uint64{128}},
		{"linux-arm64", structType("Words", typeI64, typeI64), []uint64{64, 64}},
		{"linux-armv7", alignedType("Narrow", 32, typeI32), []uint64{32, 32, 32, 32, 32, 32, 32, 32}},
		{"linux-armv7", raised, []uint64{64, 64}},
	} {
		fixture := fixtureNamed(t, test.target)
		classification, err := fixture.model.ClassifyParameter(abi.ConventionC, "main::f", 0, fixture.value(test.value))
		if err != nil {
			t.Fatalf("%s %s: %v", test.target, test.value.c, err)
		}
		info, err := classification.Info().Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		widths := []uint64{}
		for _, part := range info.Parts {
			widths = append(widths, part.WidthBits)
		}
		if len(widths) != len(test.widths) || widths[0] != test.widths[0] {
			t.Errorf("%s passes %s as %v, want %v", test.target, test.value.c, widths, test.widths)
		}
	}
}

// A large struct in stack memory would need an aligned copy the 32-bit Arm
// convention does not make.
// Rules: rules/platform/abi.md — §§ 15, 25.
func TestArmRejectsALargeRaisedStructByValue(t *testing.T) {
	fixture := fixtureNamed(t, "linux-armv7")
	large := alignedType("LargeRaised", 32, arrayType(typeI32, 40))
	if _, err := fixture.model.ClassifyParameter(abi.ConventionC, "main::f", 0, fixture.value(large)); err == nil || !strings.Contains(err.Error(), "its own minAlign") {
		t.Fatalf("error = %v", err)
	}
	if _, err := fixture.model.ClassifyParameter(abi.ConventionC, "main::f", 0, fixture.value(structType("LargePlain", arrayType(typeI32, 40)))); err != nil {
		t.Fatal(err)
	}
}
