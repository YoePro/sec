package layout

import (
	"fmt"
	"math/big"
)

// MaximumExplicitAlignmentLog2 is log2 of the largest explicit alignment a
// verified target supports: the native-track code generator's documented
// maximum, 2^32 bytes (layout.md § 28(2), owner decision 2026-12-15).
const MaximumExplicitAlignmentLog2 = 32

// explicitModifierKey distinguishes requirements whose MD-019 modifiers
// differ, so a snapshot never reuses one placement for another; empty when
// no modifier is written.
// Rules: rules/memory/layout.md — §§ 26, 47.3(4).
func explicitModifierKey(requirement LayoutRequirement) string {
	if requirement.Kind != LayoutStruct || (requirement.Pack == nil && requirement.MinAlign == nil && !explicitFieldModifiers(requirement.Fields)) {
		return ""
	}
	text := func(value *big.Int) string {
		if value == nil {
			return "-"
		}
		return value.String()
	}
	key := "|explicit:" + text(requirement.Pack) + "," + text(requirement.MinAlign)
	for _, field := range requirement.Fields {
		key += ";" + field.Name + "=" + text(field.MinAlign) + "@" + text(field.ByteOffset)
	}
	return key
}

// explicitFieldModifiers reports whether any stored field carries an MD-019
// minAlign or byteOffset modifier.
// Rules: rules/declarations/struct.md — § 15A(1).
func explicitFieldModifiers(fields []FieldRequirement) bool {
	for _, field := range fields {
		if field.MinAlign != nil || field.ByteOffset != nil {
			return true
		}
	}
	return false
}

// maxMinimum is the larger of two optional explicit minima.
// Rules: rules/memory/layout.md — § 28(6).
func maxMinimum(left, right *big.Int) *big.Int {
	switch {
	case right == nil:
		return left
	case left == nil || right.Cmp(left) > 0:
		return new(big.Int).Set(right)
	default:
		return left
	}
}

// powerOfTwo reports a positive power of two (MD-019 alignment arguments).
// Rules: rules/declarations/struct.md — § 15A(2)-(3).
func powerOfTwo(value *big.Int) bool {
	return value != nil && value.Sign() > 0 && value.BitLen()-1 == int(value.TrailingZeroBits())
}

// explicitFieldAlignment is the alignment a stored field is placed by: that of
// its type capped by pack(N), then raised by the minima the cap may not lower,
// which it also returns.
// Rules: rules/memory/layout.md — §§ 28(5)-(7), 47.3(4).
func explicitFieldAlignment(path string, pack *big.Int, field FieldRequirement, child ResolvedLayout) (effective, minimum *big.Int, err error) {
	if field.MinAlign != nil && !powerOfTwo(field.MinAlign) {
		return nil, nil, fmt.Errorf("%s minAlign(%s) is not a positive power of two", path, field.MinAlign)
	}
	effective = new(big.Int).Set(child.AlignBytes)
	if pack != nil && effective.Cmp(pack) > 0 {
		effective.Set(pack)
	}
	minimum = maxMinimum(child.ExplicitMinAlign, field.MinAlign)
	if minimum != nil && minimum.Cmp(effective) > 0 {
		effective.Set(minimum)
	}
	return effective, minimum, nil
}

// resolveExplicitStruct places a struct with MD-019 modifiers. Each field's
// effective alignment is its type alignment capped by pack(N), then raised by
// every minimum the cap may not lower: the field type's own explicit minima
// (type-level minAlign, nested explicit minima and verified atomic minima)
// and the field's minAlign. byteOffset(N) places the field exactly at N,
// which must not precede the extent already placed (no reorder or overlap)
// and must satisfy the effective alignment; the cursor continues from that
// field's end. The aggregate alignment is the maximum effective alignment,
// raised by the type-level minAlign; the size is the cursor aligned to it.
// Every step is checked against the plan's maximum byte extent.
// Rules: rules/memory/layout.md — §§ 27(5)-(6), 28(5)-(7), 29(1)-(5), 47.3(1)-(5);
// rules/declarations/struct.md — § 15A; MD-019 correction §§ 3-7, 10(1)-(3).
func (r *Resolver) resolveExplicitStruct(base ResolvedLayout, key string, requirement LayoutRequirement) LayoutID {
	invalid := func(message string) LayoutID {
		base.Completeness, base.Missing = LayoutInvalid, []string{message}
		return r.publish(base, key)
	}
	for name, value := range map[string]*big.Int{"pack": requirement.Pack, "minAlign": requirement.MinAlign} {
		if value != nil && !powerOfTwo(value) {
			return invalid(fmt.Sprintf("%s %s(%s) is not a positive power of two", base.TypeIdentity, name, value))
		}
	}
	state := ResolvedLayout{}
	children := make([]ResolvedLayout, len(requirement.Fields))
	for index, field := range requirement.Fields {
		child := r.child(key, field.Requirement)
		children[index] = child
		base.Fields = append(base.Fields, ResolvedFieldLayout{Index: index, Name: field.Name, Layout: child.ID})
		propagate(&state, child, field.Name)
	}
	if id, done := r.memo[key]; done {
		return id
	}
	if state.Completeness != "" {
		base.Completeness, base.Missing = state.Completeness, state.Missing
		if state.Completeness == LayoutIncomplete {
			base.Missing = append(base.Missing, "explicit struct placement (MD-019)")
		}
		return r.publish(base, key)
	}
	cursor, alignment := new(big.Int), big.NewInt(1)
	minimum := requirement.MinAlign
	for index, child := range children {
		field := requirement.Fields[index]
		path := base.TypeIdentity + "." + field.Name
		effective, fieldMinimum, err := explicitFieldAlignment(path, requirement.Pack, field, child)
		if err != nil {
			return invalid(err.Error())
		}
		var offset *big.Int
		if field.ByteOffset != nil {
			offset = new(big.Int).Set(field.ByteOffset)
			switch {
			case offset.Sign() < 0:
				return invalid(fmt.Sprintf("%s byteOffset(%s) is negative", path, offset))
			case offset.Cmp(cursor) < 0:
				return invalid(fmt.Sprintf("%s byteOffset(%s) overlaps or reorders the fields placed before it, which end at byte %s", path, offset, cursor))
			case new(big.Int).Mod(offset, effective).Sign() != 0:
				return invalid(fmt.Sprintf("%s byteOffset(%s) violates the field's required alignment %s", path, offset, effective))
			}
		} else if offset, err = r.arithmetic.AlignUp(path, cursor, effective); err != nil {
			return invalid(err.Error())
		}
		if cursor, err = r.arithmetic.CheckedAdd(path, offset, child.SizeBytes); err != nil {
			return invalid(err.Error())
		}
		base.Fields[index].Offset = offset
		if effective.Cmp(alignment) > 0 {
			alignment.Set(effective)
		}
		minimum = maxMinimum(minimum, fieldMinimum)
	}
	if requirement.MinAlign != nil && requirement.MinAlign.Cmp(alignment) > 0 {
		base.MemberAlign = new(big.Int).Set(alignment)
		alignment.Set(requirement.MinAlign)
	}
	size, err := r.arithmetic.AlignUp(base.TypeIdentity, cursor, alignment)
	if err != nil {
		return invalid(err.Error())
	}
	base.SizeBytes, base.AlignBytes, base.Completeness = size, alignment, LayoutComplete
	if minimum != nil {
		base.ExplicitMinAlign = new(big.Int).Set(minimum)
	}
	base.Provenance = "explicit struct placement (MD-019; layout.md § 47.3(4))"
	return r.publish(base, key)
}
