package abi

import "sec/internal/layout"

// flattened lists the one or two members of a small struct with C bitfields as
// the RISC-V conventions with floating registers see them. It is empty when the
// struct does not travel by its members.
//
// Each bitfield, also an unnamed one, is an integer member of its own. A
// zero-width one is no member, but a struct with one beside two members in the
// same struct stays in integer registers.
// Rules: rules/platform/abi.md — § 15; rules/platform/ffi.md — § 20.
func (model *Model) flattened(resolved layout.ResolvedLayout) []leaf {
	var members []leaf
	if !model.flatten(&members, resolved, 0) {
		return nil
	}
	for _, member := range members {
		if member.floating {
			return members
		}
	}
	return nil
}

// flatten appends the members of one layout at base and reports whether the
// value can still travel by its members.
// Rules: rules/platform/abi.md — § 15.
func (model *Model) flatten(members *[]leaf, resolved layout.ResolvedLayout, base uint64) bool {
	word := model.physical.word
	add := func(offset, size uint64, floating bool) bool {
		*members = append(*members, leaf{offset: base + offset, size: size, floating: floating})
		return size <= word && len(*members) <= 2
	}
	switch resolved.Kind {
	case layout.LayoutNamed, layout.LayoutEnum:
		next, ok := model.layouts.Layout(resolved.Carrier)
		return ok && model.flatten(members, next, base)
	case layout.LayoutScalar:
		return len(resolved.Fields) == 0 && resolved.Scalar != layout.ScalarAddress && add(0, resolved.SizeBytes.Uint64(), resolved.Scalar == layout.ScalarFloat)
	case layout.LayoutArray:
		element, ok := model.layouts.Layout(resolved.Element)
		if !ok || resolved.Count == nil || !resolved.Count.IsUint64() || !element.Complete() {
			return false
		}
		for index := uint64(0); index < resolved.Count.Uint64(); index++ {
			before := len(*members)
			if !model.flatten(members, element, base+index*element.SizeBytes.Uint64()) {
				return false
			}
			if len(*members) == before {
				break // No element has a member.
			}
		}
		return true
	case layout.LayoutStruct:
		if resolved.Overlapping {
			return false
		}
		zero, next := false, 0
		bits := func(first uint64, width uint16) bool {
			// The register holds the bytes from the first bit on; the bits
			// above the bitfield have no meaning.
			start, end := first/8, (first+uint64(width)+7)/8
			size := uint64(1)
			for size < end-start {
				size *= 2
			}
			return width <= uint16(word*8) && add(start, size, false)
		}
		unnamed := func(limit int) bool {
			for ; next < len(resolved.UnnamedBitfields) && resolved.UnnamedBitfields[next].Before <= limit; next++ {
				field := resolved.UnnamedBitfields[next]
				if field.Width == 0 {
					zero = true
				} else if !bits(field.FirstBit, field.Width) || zero && len(*members) == 2 {
					return false
				}
			}
			return true
		}
		for index, field := range resolved.Fields {
			if !unnamed(index) {
				return false
			}
			if place := field.Bitfield; place != nil {
				if !bits(resolved.Fields[place.Storage].Offset.Uint64()*8+uint64(place.FirstBit), place.Width) {
					return false
				}
			} else if next, ok := model.layouts.Layout(field.Layout); !ok || !model.flatten(members, next, base+field.Offset.Uint64()) {
				return false
			}
			if zero && len(*members) == 2 {
				return false
			}
		}
		return unnamed(len(resolved.Fields))
	}
	return false
}
