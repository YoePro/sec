package layout

import "math/big"

// resolveOverlapping places the members of a C union: each at byte 0, the
// value as large as the largest one rounded up to the strictest alignment.
// Rules: rules/platform/ffi.md — § 18; rules/memory/layout.md — § 5(6).
func (r *Resolver) resolveOverlapping(base ResolvedLayout, key string, members []FieldRequirement) LayoutID {
	base.Overlapping = true
	if len(members) == 0 {
		base.Completeness, base.Missing = LayoutInvalid, []string{base.TypeIdentity + " has no members"}
		return r.publish(base, key)
	}
	state := ResolvedLayout{}
	children := make([]ResolvedLayout, len(members))
	for index, member := range members {
		child := r.child(key, member.Requirement)
		children[index] = child
		base.Fields = append(base.Fields, ResolvedFieldLayout{Index: index, Name: member.Name, Layout: child.ID})
		propagate(&state, child, member.Name)
	}
	if id, done := r.memo[key]; done {
		// A cycle through this union already published it as invalid.
		return id
	}
	if state.Completeness != "" {
		base.Completeness, base.Missing = state.Completeness, state.Missing
		return r.publish(base, key)
	}
	extent, alignment := new(big.Int), big.NewInt(1)
	for index, child := range children {
		base.Fields[index].Offset = new(big.Int)
		if child.SizeBytes.Cmp(extent) > 0 {
			extent.Set(child.SizeBytes)
		}
		if child.AlignBytes.Cmp(alignment) > 0 {
			alignment.Set(child.AlignBytes)
		}
		base.ExplicitMinAlign = maxMinimum(base.ExplicitMinAlign, child.ExplicitMinAlign)
	}
	size, err := r.arithmetic.AlignUp(base.TypeIdentity, extent, alignment)
	if err != nil {
		base.Completeness, base.Missing = LayoutInvalid, []string{err.Error()}
		return r.publish(base, key)
	}
	base.SizeBytes, base.AlignBytes, base.Completeness = size, alignment, LayoutComplete
	base.Provenance = "C union placement (ffi.md § 18)"
	return r.publish(base, key)
}
