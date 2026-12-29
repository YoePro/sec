package abi

import (
	"slices"

	"sec/internal/layout"
)

// extendedBits is the width of x87's extended format, stored in 16 bytes.
const extendedBits = 80

// eightbyte is the unit System V classifies.
const eightbyte = 8

// eightbyteClass is the System V class of one eightbyte.
type eightbyteClass uint8

const (
	noClass eightbyteClass = iota
	integerEightbyte
	floatingEightbyte
	x87Eightbyte
	x87UpperEightbyte
	memoryEightbyte
)

// extended reports a value with an x87 `long double` under System V, whose
// floating scalars above 8 bytes are all of that format.
// Rules: rules/platform/abi.md — § 15; rules/platform/ffi.md — § 5.
func (value shape) extended() bool {
	return slices.ContainsFunc(value.leaves, func(member leaf) bool { return member.floating && member.size == 16 })
}

// merge combines the class of one member with that of the members before it.
// Rules: rules/platform/abi.md — § 15.
func (class eightbyteClass) merge(member eightbyteClass) eightbyteClass {
	switch {
	case class == member || member == noClass:
		return class
	case class == noClass || member == memoryEightbyte:
		return member
	case class == memoryEightbyte:
		return class
	case class == integerEightbyte || member == integerEightbyte:
		return integerEightbyte
	case class >= x87Eightbyte || member >= x87Eightbyte:
		return memoryEightbyte
	}
	return floatingEightbyte
}

// eightbytes classifies the two eightbytes of a value with an x87 member. The
// merge depends on how members nest, so it follows the layout and not the
// flat list of leaves.
// Rules: rules/platform/abi.md — § 15; package25 § 15.
func (model *Model) eightbytes(resolved layout.ResolvedLayout, base uint64) [2]eightbyteClass {
	var classes [2]eightbyteClass
	merge := func(member [2]eightbyteClass) {
		classes[0], classes[1] = classes[0].merge(member[0]), classes[1].merge(member[1])
	}
	child := func(id layout.LayoutID, offset uint64) {
		if next, ok := model.layouts.Layout(id); ok {
			merge(model.eightbytes(next, base+offset))
		}
	}
	switch {
	case resolved.Kind == layout.LayoutNamed || resolved.Kind == layout.LayoutEnum || resolved.Kind == layout.LayoutAtomic:
		child(resolved.Carrier, 0)
		return classes
	case resolved.Kind == layout.LayoutScalar && resolved.Scalar == layout.ScalarFloat && resolved.SizeBytes.Uint64() == 2*eightbyte:
		return [2]eightbyteClass{x87Eightbyte, x87UpperEightbyte}
	case resolved.Kind == layout.LayoutScalar && resolved.Scalar == layout.ScalarFloat:
		classes[base/eightbyte] = floatingEightbyte
		return classes
	case resolved.Kind == layout.LayoutArray:
		element, ok := model.layouts.Layout(resolved.Element)
		for offset := uint64(0); ok && offset < resolved.SizeBytes.Uint64(); offset += max(element.SizeBytes.Uint64(), 1) {
			merge(model.eightbytes(element, base+offset))
		}
	case resolved.Kind == layout.LayoutStruct:
		for _, field := range resolved.Fields {
			if field.Bitfield == nil {
				child(field.Layout, field.Offset.Uint64())
				continue
			}
			if next, ok := model.layouts.Layout(field.Layout); ok {
				merge(integerBytes(base+field.Offset.Uint64(), next.SizeBytes.Uint64()))
			}
		}
	default:
		return integerBytes(base, resolved.SizeBytes.Uint64())
	}
	// An aggregate whose upper eightbyte is in memory is so as a whole, and
	// normally also one with the upper half of an x87 value alone.
	if classes[1] == memoryEightbyte || classes[1] == x87UpperEightbyte && classes[0] != x87Eightbyte && !model.physical.loneX87Upper {
		classes[0] = memoryEightbyte
	}
	return classes
}

// integerBytes is the class of integer content at [base, base+size).
// Rules: rules/platform/abi.md — § 15.
func integerBytes(base, size uint64) [2]eightbyteClass {
	var classes [2]eightbyteClass
	for index := range classes {
		start := uint64(index) * eightbyte
		if base < start+eightbyte && start < base+size {
			classes[index] = integerEightbyte
		}
	}
	return classes
}

// extendedValue transports a value with an x87 member. The x87 registers carry
// results only.
// Rules: rules/platform/abi.md — § 15.
func (c classifier) extendedValue(inMemory func(string) ABIArgSpec) (ABIArgSpec, *ABIArgSpec) {
	lower, upper := c.value.x87[0], c.value.x87[1]
	if lower == x87Eightbyte && upper == x87UpperEightbyte && c.returned() {
		part := c.part(FloatingClass, 0, c.value.size)
		part.WidthBits = extendedBits
		return c.direct("an x87 result", part), nil
	}
	if lower != integerEightbyte {
		return inMemory("an x87 value is in memory"), nil
	}
	class := IntegerClass
	if upper != integerEightbyte {
		class = FloatingClass
	}
	primary := c.direct("eightbyte classification", c.part(IntegerClass, 0, eightbyte), c.part(class, eightbyte, eightbyte))
	if c.returned() {
		return primary, nil
	}
	alternative := c.memory("the eightbytes do not all fit the remaining registers")
	return primary, &alternative
}
