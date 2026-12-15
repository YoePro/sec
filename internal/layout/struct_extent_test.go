package layout

import (
	"math/big"
	"strings"
	"testing"
)

// TestStructExtentOverflow covers the checked-overflow part of P24-53: an
// ordinary struct whose placed fields exceed the 32-bit maximum byte extent is
// invalid with the exact requested extent, the target maximum and the struct
// path, while the same struct fits on a 64-bit plan.
func TestStructExtentOverflow(t *testing.T) {
	element := scalar("int64", ScalarSigned, 64, false)
	half := LayoutRequirement{TypeIdentity: "array:fixed:201326592:int64", Kind: LayoutArray, Element: &element, Count: big.NewInt(201326592)}
	big2 := LayoutRequirement{TypeIdentity: "main::Big", Kind: LayoutStruct, Fields: []FieldRequirement{
		{Name: "a", Requirement: half},
		{Name: "b", Requirement: half},
	}}
	narrow, _ := NewResolver(layoutTestPlan(32), testAlignments())
	if field := narrow.Resolve(half); !field.Complete() {
		t.Fatalf("each field fits on 32-bit: %s %v", field.Completeness, field.Missing)
	}
	layout := narrow.Resolve(big2)
	missing := strings.Join(layout.Missing, " ")
	if layout.Completeness != LayoutInvalid || !strings.Contains(missing, "main::Big") || !strings.Contains(missing, "3221225472") || !strings.Contains(missing, "2147483647") {
		t.Fatalf("32-bit overflowing struct = %s %v", layout.Completeness, layout.Missing)
	}
	wide, _ := NewResolver(layoutTestPlan(64), testAlignments())
	if fits := wide.Resolve(big2); !fits.Complete() || fits.SizeBytes.Int64() != 3221225472 || fieldOffsets(fits)[1] != 1610612736 {
		t.Fatalf("64-bit struct = %s size=%v offsets=%v %v", fits.Completeness, fits.SizeBytes, fieldOffsets(fits), fits.Missing)
	}
}
