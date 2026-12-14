package layout

import (
	"fmt"
	"math/big"
)

// resolveVariant resolves a tagged union, Result or Option under the native
// contract (P24-22, owner decision 2026-12-14): the tag is the smallest
// IntegerStorage(8/16/32) holding the variant count, its value the
// declaration index, placed first; the payload area has the maximum payload
// size and alignment and starts at AlignUp(tagSize, payloadAlign), shared by
// every variant. Placement is the ordinary native algorithm, so the union is
// sized and aligned like the struct {tag, payload-area}. No niche
// optimization. A by-value cycle through a payload is invalid (§ 15(7)).
// Rules: rules/memory/layout.md — §§ 15(1)–(9), 16(1)–(5), 47.3(2).
func (r *Resolver) resolveVariant(base ResolvedLayout, key string, requirement LayoutRequirement) LayoutID {
	count := len(requirement.Variants)
	if count == 0 {
		base.Completeness, base.Missing = LayoutInvalid, []string{"tagged union without variants"}
		return r.publish(base, key)
	}
	tagWidth := uint16(8)
	for tagWidth < 32 && uint64(count-1)>>tagWidth != 0 {
		tagWidth *= 2
	}
	if tagWidth == 32 && uint64(count-1)>>32 != 0 {
		base.Completeness, base.Missing = LayoutInvalid, []string{fmt.Sprintf("tagged union with %d variants exceeds a 32-bit tag", count)}
		return r.publish(base, key)
	}
	tagRequirement := LayoutRequirement{TypeIdentity: fmt.Sprintf("uint%d", tagWidth), Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: tagWidth}
	tag := r.child(key, tagRequirement)
	state := ResolvedLayout{}
	propagate(&state, tag, "tag")
	names := map[string]bool{}
	payloads := make([]ResolvedLayout, count)
	for index, variant := range requirement.Variants {
		if variant.Name == "" || names[variant.Name] {
			base.Completeness, base.Missing = LayoutInvalid, []string{fmt.Sprintf("tagged-union variant %d is unnamed or duplicated", index)}
			return r.publish(base, key)
		}
		names[variant.Name] = true
		entry := ResolvedVariantLayout{Index: index, Name: variant.Name, Tag: big.NewInt(int64(index))}
		if variant.Payload != nil {
			payloads[index] = r.child(key, *variant.Payload)
			entry.Payload = payloads[index].ID
			propagate(&state, payloads[index], variant.Name)
		}
		base.Variants = append(base.Variants, entry)
	}
	if id, done := r.memo[key]; done {
		// A cycle through a payload already published this union as invalid.
		return id
	}
	base.Fields = []ResolvedFieldLayout{{Index: 0, Name: "tag", Layout: tag.ID}}
	if state.Completeness != "" {
		base.Completeness, base.Missing = state.Completeness, state.Missing
		if state.Completeness == LayoutIncomplete {
			base.Missing = append(base.Missing, "tagged-union payload placement (layout.md § 15(9))")
		}
		return r.publish(base, key)
	}
	payloadSize, payloadAlign := new(big.Int), big.NewInt(1)
	for _, payload := range payloads {
		if payload.ID == 0 {
			continue
		}
		if payload.SizeBytes.Cmp(payloadSize) > 0 {
			payloadSize = new(big.Int).Set(payload.SizeBytes)
		}
		if payload.AlignBytes.Cmp(payloadAlign) > 0 {
			payloadAlign = new(big.Int).Set(payload.AlignBytes)
		}
	}
	path := base.TypeIdentity + ".payload"
	offset, err := r.arithmetic.AlignUp(path, tag.SizeBytes, payloadAlign)
	var end, size *big.Int
	if err == nil {
		end, err = r.arithmetic.CheckedAdd(path, offset, payloadSize)
	}
	alignment := new(big.Int).Set(tag.AlignBytes)
	if payloadAlign.Cmp(alignment) > 0 {
		alignment.Set(payloadAlign)
	}
	if err == nil {
		size, err = r.arithmetic.AlignUp(base.TypeIdentity, end, alignment)
	}
	if err != nil {
		base.Completeness, base.Missing = LayoutInvalid, []string{err.Error()}
		return r.publish(base, key)
	}
	base.Fields[0].Offset = new(big.Int)
	for index := range base.Variants {
		base.Variants[index].Offset = new(big.Int).Set(offset)
	}
	base.SizeBytes, base.AlignBytes, base.Completeness = size, alignment, LayoutComplete
	base.ValidBitPattern = fmt.Sprintf("tag in 0..%d; only the active variant's payload bytes are meaningful", count-1)
	base.Provenance = fmt.Sprintf("native tagged union: uint%d tag first, payload area at %s (layout.md § 15(9))", tagWidth, offset)
	return r.publish(base, key)
}
