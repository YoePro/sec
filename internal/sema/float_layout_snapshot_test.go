package sema

import "testing"

// Detached snapshot types omit FloatBits; float32/float64 still map to their
// fixed widths and target-sized float stays target-sized, so a struct with
// float fields reached through Semantic IR resolves instead of "float width 0".
// Rules: rules/memory/layout.md — § 18; rules/types/types.md — § 11.
func TestFloatLayoutWidthFromSnapshotTypes(t *testing.T) {
	a := NewAnalyzer()
	for _, c := range []struct {
		name   string
		width  uint16
		target bool
	}{{"float32", 32, false}, {"float64", 64, false}, {"float", 0, true}} {
		requirement := a.LayoutRequirementOf(Type{Name: c.name, Kind: FloatType})
		if requirement.WidthBits != c.width || requirement.TargetSized != c.target {
			t.Fatalf("%s: width %d target-sized %t", c.name, requirement.WidthBits, requirement.TargetSized)
		}
	}
	snapshot := semanticSnapshotType(builtinType("float64"))
	if requirement := a.LayoutRequirementOf(snapshot); requirement.WidthBits != 64 {
		t.Fatalf("snapshot float64 width %d (FloatBits %d)", requirement.WidthBits, snapshot.FloatBits)
	}
}
