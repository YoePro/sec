package layout

import (
	"fmt"
	"math/big"
)

// ElementDisplacement returns the exact byte displacement `index × stride` of
// element `index` within a complete fixed array layout. The index must be a
// proven in-bounds index (0 ≤ index < N), so a zero-length array never yields
// an element displacement. A zero-sized element has stride zero; the
// displacement is a layout fact and authorizes no pointer arithmetic or
// address identity (layout.md § 47.4(1)).
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 10, 15, 37;
// rules/memory/layout.md — §§ 12, 24(4–5), 47.4(1).
func (r *Resolver) ElementDisplacement(array LayoutID, index *big.Int) (*big.Int, error) {
	layout, ok := r.Layout(array)
	if !ok || layout.Kind != LayoutArray {
		return nil, fmt.Errorf("element displacement requires a published fixed-array layout")
	}
	if !layout.Complete() || layout.Count == nil {
		return nil, fmt.Errorf("element displacement in %s requires a complete layout (%s)", layout.TypeIdentity, layout.Completeness)
	}
	if index == nil || index.Sign() < 0 || index.Cmp(layout.Count) >= 0 {
		return nil, fmt.Errorf("element index %v is outside %s (count %s); no element exists to address", index, layout.TypeIdentity, layout.Count)
	}
	element, ok := r.Layout(layout.Element)
	if !ok || !element.Complete() {
		return nil, fmt.Errorf("element displacement in %s requires a complete element layout", layout.TypeIdentity)
	}
	stride, err := r.arithmetic.StrideOf(layout.TypeIdentity, element.SizeBytes, element.AlignBytes, new(big.Int))
	if err != nil {
		return nil, err
	}
	return r.arithmetic.CheckedMul(layout.TypeIdentity+"[index]", stride, index)
}
