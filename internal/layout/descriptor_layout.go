package layout

import "fmt"

// resolveDescriptor resolves the selected descriptor families. The string
// descriptor on hosted, freestanding and rtos plans is exactly {data, byte_len}:
// a plan-width data address then the payload byte count as an unsigned
// integer of the plan's index width, placed natively (no capacity, rune count
// or ownership field; backing storage is never part of the size). Every other
// descriptor family, and string on another profile, stays unsupported until
// its plan records a representation; nothing is guessed.
// Rules: rules/memory/layout.md — §§ 20(2)–(8), 21(2)–(3).
func (r *Resolver) resolveDescriptor(base ResolvedLayout, key string, requirement LayoutRequirement) LayoutID {
	base.Descriptor = requirement.Descriptor
	switch {
	case requirement.Descriptor == "string" && (r.plan.Profile == "hosted" || r.plan.Profile == "freestanding" || r.plan.Profile == "rtos"):
		width := r.plan.PointerWidthBits
		data := LayoutRequirement{TypeIdentity: fmt.Sprintf("address%d", width), Kind: LayoutScalar, Scalar: ScalarAddress}
		length := LayoutRequirement{TypeIdentity: fmt.Sprintf("uint%d", width), Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: width}
		base.Provenance = "string descriptor {data, byte_len} (layout.md § 20(6))"
		base.ValidBitPattern = "byte_len payload bytes of UTF-8 at data; data is never read when byte_len is 0"
		return r.resolveAggregate(base, key, []FieldRequirement{{Name: "data", Requirement: data}, {Name: "byte_len", Requirement: length}},
			"string descriptor placement (layout.md § 20(6))")
	case requirement.Descriptor == "string":
		base.Completeness, base.Missing = LayoutUnsupported, []string{fmt.Sprintf("string descriptor on profile %q (layout.md § 20(2): no recorded plan descriptor)", r.plan.Profile)}
	default:
		family := requirement.Descriptor
		if family == "" {
			family = "unselected"
		}
		base.Completeness, base.Missing = LayoutUnsupported, []string{fmt.Sprintf("%s descriptor representation (later P24 stage)", family)}
	}
	return r.publish(base, key)
}
