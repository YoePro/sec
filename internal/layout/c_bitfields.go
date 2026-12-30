package layout

import (
	"fmt"
	"math/big"
)

// CBitfieldRule says how the C compilers of a target place bitfields.
// Rules: rules/platform/abi.md — § 20; rules/platform/ffi.md — § 20.
type CBitfieldRule string

const (
	// CBitfieldUnresolved: the target has no rule Sec may assume.
	CBitfieldUnresolved CBitfieldRule = ""
	// CBitfieldTypeUnits is the System V rule: a bitfield follows the previous
	// one unless it would cross a unit of its own type; an unnamed bitfield
	// does not raise the alignment of the struct.
	CBitfieldTypeUnits CBitfieldRule = "type-units"
	// CBitfieldTypeUnitsAligned is the Arm rule: as CBitfieldTypeUnits, but an
	// unnamed bitfield, also one of zero width, raises the alignment too.
	CBitfieldTypeUnitsAligned CBitfieldRule = "type-units-aligned"
	// CBitfieldAllocationUnits is the Microsoft rule: bitfields of equally large
	// types share one whole unit of the type while it has room.
	CBitfieldAllocationUnits CBitfieldRule = "allocation-units"
)

// BitfieldRequirement marks a field as a C bitfield of Width bits; its
// Requirement is the C base type.
// Rules: rules/platform/ffi.md — § 20.
type BitfieldRequirement struct{ Width uint16 }

// UnnamedBitfieldRequirement is a `_` bitfield, placed before the field with
// the index Before. A zero width ends the current unit.
// Rules: rules/platform/ffi.md — § 20.
type UnnamedBitfieldRequirement struct {
	Before      int
	Width       uint16
	Requirement LayoutRequirement
}

// ResolvedBitfield is the place of one C bitfield. The bytes that hold it are
// the layout of the field with the index Storage; every other bitfield that
// shares them has a layout of zero bytes. FirstBit counts from the least
// significant bit of those bytes read in little-endian order.
// Rules: rules/platform/ffi.md — §§ 20, 50.
type ResolvedBitfield struct {
	Storage  int
	FirstBit uint16
	Width    uint16
	// BaseBytes is the size of the C base type.
	BaseBytes uint16
}

// ResolvedUnnamedBitfield is the place of a `_` bitfield before the field with
// the index Before: no field holds it, but a calling convention can count it.
// FirstBit counts from the start of the struct. A zero width takes no place.
// Rules: rules/platform/ffi.md — § 20; rules/platform/abi.md — § 15.
type ResolvedUnnamedBitfield struct {
	Before   int
	FirstBit uint64
	Width    uint16
}

// hasBitfields reports a struct requirement with C bitfields of its own.
// Rules: rules/platform/ffi.md — § 20.
func (requirement LayoutRequirement) hasBitfields() bool {
	for _, field := range requirement.Fields {
		if field.Bitfield != nil {
			return true
		}
	}
	return len(requirement.UnnamedBitfields) != 0
}

// bitfieldPlacer walks the members of one C struct in declaration order. All
// positions are exact bit offsets from the start of the struct.
type bitfieldPlacer struct {
	rule   CBitfieldRule
	pack   *big.Int
	cursor *big.Int
	align  *big.Int
	// unitBytes and unitLeft describe the open allocation unit of the
	// Microsoft rule: the size of its type and its unused bits.
	unitBytes, unitLeft uint64
	open                bool
}

// alignBits rounds a bit offset up to a multiple of a byte alignment.
// Rules: rules/memory/layout.md — § 28.
func alignBits(offset, bytes *big.Int) *big.Int {
	unit := new(big.Int).Lsh(bytes, 3)
	rounded := new(big.Int).Add(offset, unit)
	rounded.Sub(rounded, big.NewInt(1))
	return rounded.Sub(rounded, new(big.Int).Mod(rounded, unit))
}

// raise lets a member take part in the alignment of the struct.
// Rules: rules/memory/layout.md — § 28(6).
func (p *bitfieldPlacer) raise(alignment *big.Int) {
	if alignment.Cmp(p.align) > 0 {
		p.align = new(big.Int).Set(alignment)
	}
}

// bitfield places one bitfield and returns its first bit. A nonempty reason
// says why no single answer exists.
// Rules: rules/platform/ffi.md — § 20; rules/platform/abi.md — § 20.
func (p *bitfieldPlacer) bitfield(width uint16, named bool, base ResolvedLayout) (first *big.Int, reason string) {
	size, natural := base.SizeBytes.Uint64(), base.AlignBytes
	capped := natural
	if p.pack != nil && p.pack.Cmp(natural) < 0 {
		capped = p.pack
	}
	if p.rule == CBitfieldAllocationUnits {
		if p.pack != nil && (width == 0 || capped.Cmp(natural) != 0 && capped.Cmp(big.NewInt(1)) != 0) {
			return nil, "the C compilers of the target place a bitfield under this pack differently"
		}
		if width == 0 {
			if p.open {
				p.cursor = alignBits(p.cursor, natural)
				p.raise(natural)
			}
			p.open = false
			return new(big.Int).Set(p.cursor), ""
		}
		if !p.open || p.unitBytes != size || uint64(width) > p.unitLeft {
			start := alignBits(p.cursor, capped)
			p.raise(capped)
			p.open, p.unitBytes, p.unitLeft = true, size, size*8
			p.cursor = new(big.Int).Add(start, new(big.Int).SetUint64(size*8))
		}
		first = new(big.Int).Sub(p.cursor, new(big.Int).SetUint64(p.unitLeft))
		p.unitLeft -= uint64(width)
		return first, ""
	}
	if named || p.rule == CBitfieldTypeUnitsAligned {
		if width == 0 {
			p.raise(natural)
		} else {
			p.raise(capped)
		}
	}
	// crosses reports a bitfield at the cursor that needs more units of the
	// given alignment than its type has.
	crosses := func(alignment *big.Int) bool {
		unit := new(big.Int).Lsh(alignment, 3)
		used := new(big.Int).Mod(p.cursor, unit)
		used.Add(used, big.NewInt(int64(width)))
		return used.Cmp(new(big.Int).SetUint64(size*8)) > 0
	}
	switch {
	case width == 0, p.pack == nil && crosses(natural):
		p.cursor = alignBits(p.cursor, natural)
	case p.pack != nil && crosses(capped):
		return nil, "the C compilers of the target disagree about a bitfield that crosses a unit under pack"
	}
	first = p.cursor
	p.cursor = new(big.Int).Add(first, big.NewInt(int64(width)))
	return first, ""
}

// resolveBitfieldStruct places a C struct or union with bitfields under the
// selected C ABI model, together with its other fields and layout modifiers.
// Rules: rules/platform/ffi.md — §§ 18, 20, 23, 49; rules/platform/abi.md — § 20;
// rules/memory/layout.md — §§ 28(5)-(7), 47.3.
func (r *Resolver) resolveBitfieldStruct(base ResolvedLayout, key string, requirement LayoutRequirement) LayoutID {
	fail := func(state LayoutCompleteness, message string) LayoutID {
		base.Completeness, base.Missing = state, []string{message}
		base.Fields = nil
		return r.publish(base, key)
	}
	rule := r.plan.CABI.BitfieldRule
	if rule == CBitfieldUnresolved || r.plan.Endianness != LittleEndian {
		return fail(LayoutUnsupported, "the target has no C bitfield placement rule")
	}
	for name, value := range map[string]*big.Int{"pack": requirement.Pack, "minAlign": requirement.MinAlign} {
		if value != nil && !powerOfTwo(value) {
			return fail(LayoutInvalid, fmt.Sprintf("%s %s(%s) is not a positive power of two", base.TypeIdentity, name, value))
		}
	}
	base.Overlapping, base.Bitfields = requirement.Overlapping, true
	for _, field := range requirement.Fields {
		base.OccupiedBitfields = base.OccupiedBitfields || field.Bitfield != nil
	}
	for _, field := range requirement.UnnamedBitfields {
		base.OccupiedBitfields = base.OccupiedBitfields || field.Width != 0
	}
	state := ResolvedLayout{}
	children := make([]ResolvedLayout, len(requirement.Fields))
	for index, field := range requirement.Fields {
		children[index] = r.child(key, field.Requirement)
		base.Fields = append(base.Fields, ResolvedFieldLayout{Index: index, Name: field.Name, Layout: children[index].ID})
		propagate(&state, children[index], field.Name)
	}
	unnamed := make([]ResolvedLayout, len(requirement.UnnamedBitfields))
	for index, field := range requirement.UnnamedBitfields {
		unnamed[index] = r.child(key, field.Requirement)
		propagate(&state, unnamed[index], "_")
	}
	if id, done := r.memo[key]; done {
		return id
	}
	if state.Completeness != "" {
		base.Completeness, base.Missing = state.Completeness, state.Missing
		return r.publish(base, key)
	}
	placer := bitfieldPlacer{rule: rule, pack: requirement.Pack, cursor: new(big.Int), align: big.NewInt(1)}
	extent, first := new(big.Int), make([]*big.Int, len(children))
	// restart begins a member of a union: each one starts at bit 0. The
	// Microsoft rule gives a bitfield member its whole unit but no alignment.
	restart := func() {
		if !requirement.Overlapping {
			return
		}
		if placer.cursor.Cmp(extent) > 0 {
			extent = placer.cursor
		}
		placer.cursor, placer.open = new(big.Int), false
	}
	place := func(width uint16, named bool, child ResolvedLayout) (*big.Int, string) {
		before := placer.align
		at, reason := placer.bitfield(width, named, child)
		if requirement.Overlapping && rule == CBitfieldAllocationUnits {
			placer.align = before
		}
		return at, reason
	}
	minimum, next := requirement.MinAlign, 0
	placeUnnamed := func(limit int) string {
		for ; next < len(unnamed) && requirement.UnnamedBitfields[next].Before <= limit; next++ {
			if requirement.Overlapping && rule == CBitfieldAllocationUnits && requirement.UnnamedBitfields[next].Width == 0 {
				return "the C compilers of the target disagree about a zero-width bitfield in a union"
			}
			restart()
			field := requirement.UnnamedBitfields[next]
			at, reason := place(field.Width, false, unnamed[next])
			if reason != "" {
				return reason
			}
			if field.Width == 0 {
				at = new(big.Int)
			}
			if !at.IsUint64() {
				return "a bitfield starts beyond the transportable extent"
			}
			base.UnnamedBitfields = append(base.UnnamedBitfields, ResolvedUnnamedBitfield{Before: field.Before, FirstBit: at.Uint64(), Width: field.Width})
		}
		return ""
	}
	for index, child := range children {
		if reason := placeUnnamed(index); reason != "" {
			return fail(LayoutUnsupported, reason)
		}
		restart()
		field := requirement.Fields[index]
		path := base.TypeIdentity + "." + field.Name
		if field.Bitfield != nil {
			at, reason := place(field.Bitfield.Width, true, child)
			if reason != "" {
				return fail(LayoutUnsupported, reason)
			}
			first[index] = at
			continue
		}
		effective, fieldMinimum, err := explicitFieldAlignment(path, requirement.Pack, field, child)
		if err != nil {
			return fail(LayoutInvalid, err.Error())
		}
		minimum, placer.open = maxMinimum(minimum, fieldMinimum), false
		at := alignBits(placer.cursor, effective)
		if field.ByteOffset != nil {
			written := new(big.Int).Lsh(field.ByteOffset, 3)
			if written.Cmp(placer.cursor) < 0 || new(big.Int).Mod(field.ByteOffset, effective).Sign() != 0 {
				return fail(LayoutInvalid, fmt.Sprintf("%s byteOffset(%s) overlaps an earlier field or violates the required alignment %s", path, field.ByteOffset, effective))
			}
			at = written
		}
		base.Fields[index].Offset = new(big.Int).Rsh(at, 3)
		placer.raise(effective)
		placer.cursor = new(big.Int).Add(at, new(big.Int).Lsh(child.SizeBytes, 3))
	}
	if reason := placeUnnamed(len(children)); reason != "" {
		return fail(LayoutUnsupported, reason)
	}
	restart()
	if !requirement.Overlapping {
		extent = placer.cursor
	}
	alignment := placer.align
	if requirement.MinAlign != nil && requirement.MinAlign.Cmp(alignment) > 0 {
		base.MemberAlign = new(big.Int).Set(alignment)
		alignment = new(big.Int).Set(requirement.MinAlign)
	}
	if message := r.storeBitfields(&base, key, requirement, children, first); message != "" {
		return fail(LayoutUnsupported, message)
	}
	size, err := r.arithmetic.AlignUp(base.TypeIdentity, new(big.Int).Rsh(alignBits(extent, big.NewInt(1)), 3), alignment)
	if err != nil {
		return fail(LayoutInvalid, err.Error())
	}
	base.SizeBytes, base.AlignBytes, base.Completeness = size, alignment, LayoutComplete
	if minimum != nil {
		base.ExplicitMinAlign = new(big.Int).Set(minimum)
	}
	base.Provenance = "C bitfield placement (" + string(rule) + "; ffi.md § 20)"
	return r.publish(base, key)
}

// storeBitfields gives every byte that holds named bitfields to one field: the
// first bitfield in it. Bitfields that share a byte share the storage.
// Rules: rules/platform/ffi.md — §§ 20, 50.
func (r *Resolver) storeBitfields(base *ResolvedLayout, key string, requirement LayoutRequirement, children []ResolvedLayout, first []*big.Int) string {
	type run struct{ storage, start, end int64 }
	var runs []run
	owner := make([]int, len(first))
	for index, at := range first {
		if at == nil {
			continue
		}
		if !at.IsInt64() {
			return "a bitfield starts beyond the transportable extent"
		}
		start, end := at.Int64()/8, (at.Int64()+int64(requirement.Fields[index].Bitfield.Width)+7)/8
		if last := len(runs) - 1; last >= 0 && !requirement.Overlapping && start < runs[last].end {
			runs[last].end = max(runs[last].end, end)
		} else {
			runs = append(runs, run{int64(index), start, end})
		}
		owner[index] = len(runs) - 1
	}
	for index, at := range first {
		if at == nil {
			continue
		}
		held := runs[owner[index]]
		if (held.end-held.start)*8 > 0xffff {
			return "too many adjacent bitfields share their bytes"
		}
		bytes, offset := held.end-held.start, held.start
		if int64(index) != held.storage {
			bytes, offset = 0, held.end
		}
		storage := r.child(key, BitfieldStorageRequirement(uint16(bytes)))
		if !storage.Complete() {
			return "the bytes of a bitfield have no layout"
		}
		base.Fields[index].Layout = storage.ID
		base.Fields[index].Offset = big.NewInt(offset)
		base.Fields[index].Bitfield = &ResolvedBitfield{Storage: int(held.storage), FirstBit: uint16(at.Int64() - 8*held.start), Width: requirement.Fields[index].Bitfield.Width, BaseBytes: uint16(children[index].SizeBytes.Uint64())}
	}
	return ""
}

// BitfieldStorageRequirement is the representation of the bytes that hold C
// bitfields: exact bytes with alignment 1, read in little-endian order, or an
// empty array for a bitfield whose bytes belong to another one.
// Rules: rules/platform/ffi.md — § 20; rules/memory/layout.md — § 17(6)–(8).
func BitfieldStorageRequirement(bytes uint16) LayoutRequirement {
	identity := fmt.Sprintf("<C bitfield storage %d>", bytes)
	if bytes == 0 {
		element := LayoutRequirement{TypeIdentity: "uint8", Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: 8}
		return LayoutRequirement{TypeIdentity: identity, Kind: LayoutArray, Element: &element, Count: new(big.Int)}
	}
	return LayoutRequirement{TypeIdentity: identity, Kind: LayoutRegister, RegisterBitWidth: bytes * 8, RegisterByteOrder: "little-endian"}
}
