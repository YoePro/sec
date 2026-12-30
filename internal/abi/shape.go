package abi

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"sec/internal/layout"
)

// expandedShapeBytes bounds the values whose scalar leaves are listed. No
// registered model reads the leaves of a larger value: the largest one that
// travels by its element classes is four 8-byte floating members.
const expandedShapeBytes = 64

// leaf is one scalar of a value's physical representation.
type leaf struct {
	offset, size uint64
	floating     bool
	address      bool
	// path is the stored-field path inside the value, for correspondence only.
	path []uint32
}

// shape is the ABI-relevant view of one complete resolved layout. Every fact
// is read from that layout; no offset, size or alignment is computed again.
// Rules: rules/platform/abi.md — §§6,15; package25 §15.
type shape struct {
	size, align uint64
	// memberAlign is align without a struct's own minAlign, which the Arm
	// conventions leave out when they place an argument.
	memberAlign uint64
	// scalar is set when the value is one scalar and not an aggregate; signed
	// tells how a narrow integer is extended.
	scalar, signed, floating bool
	// variant marks overlapping alternatives, never a homogeneous aggregate.
	variant bool
	// overlapping marks a value that is or holds a C union, whose members all
	// appear among the leaves.
	overlapping bool
	// bitfields marks a value that is or holds a struct with C bitfields, and
	// occupied that one of them has a width above zero.
	// bitfieldCount counts the named ones and bitfieldBase is the size of the
	// base type of the last; their bytes appear as integer leaves, bitfieldBytes
	// of them.
	bitfields, occupied                        bool
	bitfieldCount, bitfieldBase, bitfieldBytes uint64
	leaves                                     []leaf
	// identity is the canonical structural spelling without source names.
	identity string
	// native names the Sec-only representation family of the value or of a
	// part of it; empty when a C interface can describe the value.
	native string
	// wide is the largest integer width in bits.
	wide uint64
	// x87 holds the merged classes of a value of at most two eightbytes with an
	// x87 member (extended.go).
	x87 [2]eightbyteClass
	// flat holds the members of a small struct with C bitfields and a floating
	// member under a convention that passes it by them (flatten.go).
	flat []leaf
}

// IncompleteRepresentationError reports a value without a complete resolved
// layout: ABI classification never invents the missing representation.
// Rules: rules/platform/abi.md — §6; package25 §§8,10.
type IncompleteRepresentationError struct {
	TypeIdentity string
	State        layout.LayoutCompleteness
	Missing      []string
}

func (failure *IncompleteRepresentationError) Error() string {
	return fmt.Sprintf("%s has no complete physical representation (%s): %s", failure.TypeIdentity, failure.State, strings.Join(failure.Missing, "; "))
}

// shapeOf reads the ABI view of one published layout.
// Rules: rules/platform/abi.md — §§6–7,15–17; package25 §§15,17.
func (model *Model) shapeOf(id layout.LayoutID) (shape, error) {
	resolved, ok := model.layouts.Layout(id)
	if !ok {
		return shape{}, fmt.Errorf("layout L%d is not published by the plan's resolver", id)
	}
	if !resolved.Complete() || resolved.SizeBytes == nil || resolved.AlignBytes == nil {
		return shape{}, &IncompleteRepresentationError{TypeIdentity: resolved.TypeIdentity, State: resolved.Completeness, Missing: append([]string(nil), resolved.Missing...)}
	}
	if !resolved.SizeBytes.IsUint64() || !resolved.AlignBytes.IsUint64() {
		return shape{}, fmt.Errorf("%s exceeds the transportable extent", resolved.TypeIdentity)
	}
	result := shape{size: resolved.SizeBytes.Uint64(), align: resolved.AlignBytes.Uint64()}
	result.memberAlign = memberAlignment(model.layouts, resolved)
	var text strings.Builder
	if err := model.walk(&result, &text, resolved, 0, nil, result.size <= expandedShapeBytes, 0); err != nil {
		return shape{}, err
	}
	if len(result.leaves) == 1 && result.leaves[0].offset == 0 && result.leaves[0].size == result.size && carriesScalar(model.layouts, resolved) {
		result.scalar, result.floating = true, result.leaves[0].floating
		result.signed = model.signedScalar(resolved)
	}
	if result.extended() && result.size == 2*eightbyte {
		result.x87 = model.eightbytes(resolved, 0)
	}
	if physical := model.physical; physical.algorithm == algorithmRISCV && physical.floats != 0 && result.bitfields && result.hasFloating() && result.size <= 2*physical.word {
		result.flat = model.flattened(resolved)
		for _, member := range result.flat {
			fmt.Fprintf(&text, "/r%d+%d", member.offset, member.size)
		}
	}
	digest := sha256.Sum256([]byte(text.String()))
	result.identity = fmt.Sprintf("s%d/a%d/%s", result.size, result.align, hex.EncodeToString(digest[:12]))
	if result.memberAlign != result.align {
		result.identity += fmt.Sprintf("/m%d", result.memberAlign)
	}
	return result, nil
}

// memberAlignment is the alignment of a value without the minAlign of the
// struct itself; one inside it, on a field or its type, still counts.
// Rules: rules/platform/abi.md — § 15.
func memberAlignment(layouts *layout.Resolver, resolved layout.ResolvedLayout) uint64 {
	for resolved.Kind == layout.LayoutNamed {
		next, ok := layouts.Layout(resolved.Carrier)
		if !ok {
			break
		}
		resolved = next
	}
	if resolved.MemberAlign != nil && resolved.MemberAlign.IsUint64() {
		return resolved.MemberAlign.Uint64()
	}
	return resolved.AlignBytes.Uint64()
}

// carriesScalar reports whether the value itself is a scalar: a named,
// enum or raw-pointer value over one scalar is, a one-field struct is not.
// Rules: rules/platform/abi.md — §§7,14–16.
func carriesScalar(layouts *layout.Resolver, resolved layout.ResolvedLayout) bool {
	for {
		switch resolved.Kind {
		case layout.LayoutScalar:
			return len(resolved.Fields) == 0
		case layout.LayoutNamed, layout.LayoutEnum, layout.LayoutAtomic:
			next, ok := layouts.Layout(resolved.Carrier)
			if !ok {
				return false
			}
			resolved = next
		case layout.LayoutDescriptor:
			return resolved.Descriptor == "rawptr" || resolved.Descriptor == "c-function" || resolved.Descriptor == "reference" && resolved.ReferencePolicy == "proven"
		default:
			return false
		}
	}
}

// signedScalar reports whether a scalar value has a signed integer carrier.
// Rules: rules/platform/abi.md — §14.
func (model *Model) signedScalar(resolved layout.ResolvedLayout) bool {
	for resolved.Kind == layout.LayoutNamed || resolved.Kind == layout.LayoutEnum || resolved.Kind == layout.LayoutAtomic {
		next, ok := model.layouts.Layout(resolved.Carrier)
		if !ok {
			return false
		}
		resolved = next
	}
	return resolved.Scalar == layout.ScalarSigned
}

// maximumShapeDepth bounds the walk of a published, hence acyclic, layout.
const maximumShapeDepth = 512

// walk appends the leaves and the structural identity of one layout at base.
// Rules: rules/platform/abi.md — §§6,15,17; rules/memory/layout.md — §§11–15,19–23.
func (model *Model) walk(result *shape, text *strings.Builder, resolved layout.ResolvedLayout, base uint64, path []uint32, expand bool, depth int) error {
	if depth > maximumShapeDepth {
		return fmt.Errorf("%s nests deeper than %d layouts", resolved.TypeIdentity, maximumShapeDepth)
	}
	child := func(id layout.LayoutID) (layout.ResolvedLayout, error) {
		next, ok := model.layouts.Layout(id)
		if !ok || !next.Complete() || next.SizeBytes == nil || !next.SizeBytes.IsUint64() {
			return layout.ResolvedLayout{}, fmt.Errorf("%s has an unpublished or incomplete part L%d", resolved.TypeIdentity, id)
		}
		return next, nil
	}
	native := func(name string) {
		if result.native == "" {
			result.native = name
		}
	}
	fields := func() error {
		fmt.Fprintf(text, "{%s,%s", resolved.SizeBytes, resolved.AlignBytes)
		for index, field := range resolved.Fields {
			next, err := child(field.Layout)
			if err != nil {
				return err
			}
			if field.Offset == nil || !field.Offset.IsUint64() {
				return fmt.Errorf("%s field %d has no resolved offset", resolved.TypeIdentity, index)
			}
			fmt.Fprintf(text, ";%s:", field.Offset)
			if field.Bitfield != nil {
				model.walkBitfield(result, text, *field.Bitfield, next.SizeBytes.Uint64(), base+field.Offset.Uint64(), append(append([]uint32(nil), path...), uint32(index)), expand)
				continue
			}
			if err := model.walk(result, text, next, base+field.Offset.Uint64(), append(append([]uint32(nil), path...), uint32(index)), expand, depth+1); err != nil {
				return err
			}
		}
		text.WriteByte('}')
		return nil
	}
	switch resolved.Kind {
	case layout.LayoutNamed, layout.LayoutEnum, layout.LayoutAtomic:
		if resolved.Kind == layout.LayoutAtomic {
			native("atomic storage")
		}
		next, err := child(resolved.Carrier)
		if err != nil {
			return err
		}
		return model.walk(result, text, next, base, path, expand, depth+1)
	case layout.LayoutScalar:
		if len(resolved.Fields) != 0 {
			native("decimal")
			return fields()
		}
		size := resolved.SizeBytes.Uint64()
		floating := resolved.Scalar == layout.ScalarFloat
		if !floating && size*8 > result.wide {
			result.wide = size * 8
		}
		switch {
		case floating:
			fmt.Fprintf(text, "f%d", size*8)
		case resolved.Scalar == layout.ScalarSigned:
			fmt.Fprintf(text, "i%d", size*8)
		case resolved.Scalar == layout.ScalarAddress:
			fmt.Fprintf(text, "p%d", size*8)
		default:
			fmt.Fprintf(text, "u%d", size*8)
		}
		if expand {
			result.leaves = append(result.leaves, leaf{offset: base, size: size, floating: floating, address: resolved.Scalar == layout.ScalarAddress, path: path})
		}
		return nil
	case layout.LayoutRegister:
		// Exact bytes with alignment 1, transported like uint8[size].
		native("register")
		size := resolved.SizeBytes.Uint64()
		fmt.Fprintf(text, "[%dx1:u8]", size)
		if result.wide < 8 {
			result.wide = 8
		}
		for index := uint64(0); expand && index < size; index++ {
			result.leaves = append(result.leaves, leaf{offset: base + index, size: 1, path: path})
		}
		return nil
	case layout.LayoutStruct:
		result.overlapping = result.overlapping || resolved.Overlapping
		result.bitfields = result.bitfields || resolved.Bitfields
		result.occupied = result.occupied || resolved.OccupiedBitfields
		if resolved.Bitfields {
			fmt.Fprintf(text, "bits%t", resolved.OccupiedBitfields)
		}
		return fields()
	case layout.LayoutDescriptor:
		if resolved.Descriptor != "rawptr" && resolved.Descriptor != "c-function" {
			native(resolved.Descriptor)
		}
		return fields()
	case layout.LayoutArray:
		element, err := child(resolved.Element)
		if err != nil {
			return err
		}
		if resolved.Count == nil || !resolved.Count.IsUint64() {
			return fmt.Errorf("%s has no transportable element count", resolved.TypeIdentity)
		}
		count, stride := resolved.Count.Uint64(), uint64(0)
		if count != 0 {
			stride = new(big.Int).Div(resolved.SizeBytes, resolved.Count).Uint64()
		}
		fmt.Fprintf(text, "[%dx%d:", count, stride)
		if err := model.walk(result, text, element, base, append(append([]uint32(nil), path...), 0), expand && count != 0, depth+1); err != nil {
			return err
		}
		text.WriteByte(']')
		if expand && element.SizeBytes.Sign() != 0 {
			var discard strings.Builder
			for index := uint64(1); index < count; index++ {
				if err := model.walk(result, &discard, element, base+index*stride, append(append([]uint32(nil), path...), uint32(index)), true, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	case layout.LayoutVariant:
		native("tagged union")
		result.variant = true
		if err := fields(); err != nil {
			return err
		}
		for index, variant := range resolved.Variants {
			text.WriteByte('|')
			if variant.Payload == 0 {
				continue
			}
			next, err := child(variant.Payload)
			if err != nil {
				return err
			}
			if variant.Offset == nil || !variant.Offset.IsUint64() {
				return fmt.Errorf("%s alternative %d has no resolved offset", resolved.TypeIdentity, index)
			}
			fmt.Fprintf(text, "%s:", variant.Offset)
			if err := model.walk(result, text, next, base+variant.Offset.Uint64(), append(append([]uint32(nil), path...), uint32(len(resolved.Fields)+index)), expand, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("%s has representation kind %q without an ABI view", resolved.TypeIdentity, resolved.Kind)
}

// walkBitfield adds a C bitfield: the bytes it stores, for itself and the
// bitfields that share them, are integers whatever its base type is.
// Rules: rules/platform/abi.md — §§15,20; rules/platform/ffi.md — § 20.
func (model *Model) walkBitfield(result *shape, text *strings.Builder, field layout.ResolvedBitfield, size, base uint64, path []uint32, expand bool) {
	fmt.Fprintf(text, "b%d+%d/%d", field.FirstBit, field.Width, field.BaseBytes)
	result.bitfieldCount++
	result.bitfieldBase = uint64(field.BaseBytes)
	result.wide = max(result.wide, 8)
	for index := uint64(0); expand && index < size; index++ {
		result.bitfieldBytes++
		result.leaves = append(result.leaves, leaf{offset: base + index, size: 1, path: path})
	}
}

// hasFloating reports a value with a floating member.
// Rules: rules/platform/abi.md — § 15.
func (value shape) hasFloating() bool {
	return slices.ContainsFunc(value.leaves, func(member leaf) bool { return member.floating })
}

// singleBitfield reports a value whose only member is one C bitfield of a base
// type as large as the value.
// Rules: rules/platform/abi.md — § 15.
func (value shape) singleBitfield() bool {
	return value.bitfieldCount == 1 && value.bitfieldBytes == uint64(len(value.leaves)) && value.bitfieldBase == value.size
}

// homogeneous returns the member size and count of a homogeneous floating
// aggregate of at most four members.
// Rules: rules/platform/abi.md — §15 homogeneous aggregates; package25 §15.
func (value shape) homogeneous() (size uint64, count int, ok bool) {
	if value.variant || value.scalar || value.occupied || len(value.leaves) == 0 || len(value.leaves) > 4 && !value.overlapping {
		return 0, 0, false
	}
	size = value.leaves[0].size
	for index, member := range value.leaves {
		if !member.floating || member.size != size || member.offset%size != 0 {
			return 0, 0, false
		}
		// Members follow each other without a gap, except that a member of a C
		// union may start again at storage another member already covered.
		position := member.offset / size
		if position > uint64(count) || !value.overlapping && position != uint64(index) {
			return 0, 0, false
		}
		count = max(count, int(position)+1)
	}
	return size, count, count <= 4 && value.size == size*uint64(count)
}

// path returns the stored-field path of the first leaf at or after a part.
// Rules: package25 §§12,50.
func (value shape) path(offset, size uint64) []uint32 {
	for _, member := range value.leaves {
		if member.offset < offset+size && offset < member.offset+member.size {
			return member.path
		}
	}
	return nil
}
