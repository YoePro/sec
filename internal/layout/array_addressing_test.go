package layout

import (
	"math/big"
	"testing"
)

// TestElementDisplacement covers P24-54: exact index × stride displacement for
// padded strides, zero-sized elements and nested arrays, with no element
// displacement for N=0 or an out-of-bounds index.
func TestElementDisplacement(t *testing.T) {
	resolver, _ := NewResolver(layoutTestPlan(64), testAlignments())
	padded := LayoutRequirement{TypeIdentity: "main::Padded", Kind: LayoutStruct, Fields: []FieldRequirement{
		{Name: "n", Requirement: scalar("int32", ScalarSigned, 32, false)},
		{Name: "b", Requirement: scalar("byte", ScalarByte, 8, false)},
	}}
	unit := LayoutRequirement{TypeIdentity: "main::Unit", Kind: LayoutStruct}
	array := func(name string, element LayoutRequirement, count int64) ResolvedLayout {
		return resolver.Resolve(LayoutRequirement{TypeIdentity: name, Kind: LayoutArray, Element: &element, Count: big.NewInt(count)})
	}
	three := array("array:fixed:3:Padded", padded, 3)
	for index, want := range []int64{0, 8, 16} {
		got, err := resolver.ElementDisplacement(three.ID, big.NewInt(int64(index)))
		if err != nil || got.Int64() != want {
			t.Errorf("Padded[3][%d] displacement = %v, %v; want %d", index, got, err, want)
		}
	}
	units := array("array:fixed:4:Unit", unit, 4)
	if got, err := resolver.ElementDisplacement(units.ID, big.NewInt(3)); err != nil || got.Sign() != 0 {
		t.Errorf("zero-sized element displacement = %v, %v; want 0", got, err)
	}
	empty := array("array:fixed:0:Padded", padded, 0)
	if got, err := resolver.ElementDisplacement(empty.ID, big.NewInt(0)); err == nil {
		t.Errorf("N=0 array produced an element displacement %v", got)
	}
	for _, index := range []*big.Int{big.NewInt(3), big.NewInt(-1), nil} {
		if got, err := resolver.ElementDisplacement(three.ID, index); err == nil {
			t.Errorf("index %v outside Padded[3] produced displacement %v", index, got)
		}
	}
	row := scalar("int16", ScalarSigned, 16, false)
	rows := LayoutRequirement{TypeIdentity: "array:fixed:3:int16", Kind: LayoutArray, Element: &row, Count: big.NewInt(3)}
	grid := array("array:fixed:2:array:fixed:3:int16", rows, 2)
	if got, err := resolver.ElementDisplacement(grid.ID, big.NewInt(1)); err != nil || got.Int64() != 6 {
		t.Errorf("grid[1] displacement = %v, %v; want 6", got, err)
	}
	if _, err := resolver.ElementDisplacement(units.Element, big.NewInt(0)); err == nil {
		t.Error("a non-array layout produced an element displacement")
	}
	huge := scalar("int64", ScalarSigned, 64, false)
	wide := resolver.Resolve(LayoutRequirement{TypeIdentity: "array:fixed:2^40:int64", Kind: LayoutArray, Element: &huge, Count: new(big.Int).Lsh(big.NewInt(1), 40)})
	if got, err := resolver.ElementDisplacement(wide.ID, new(big.Int).Sub(wide.Count, big.NewInt(1))); err != nil || got.Cmp(new(big.Int).Mul(big.NewInt(8), new(big.Int).Sub(wide.Count, big.NewInt(1)))) != 0 {
		t.Errorf("last element of a 2^40 array = %v, %v", got, err)
	}
}
