package layout

import (
	"fmt"
	"math/big"
)

// ResolvedPadding is the padding record of one complete layout (P24-29):
// byte runs that carry no semantic content (interior and tail padding of
// structs and descriptors, the gap between a tag and its payload area, and
// the tail after it), repeated per element inside fixed arrays. The variant
// payload area is not padding; its meaning follows the active tag and is
// listed by ValidityOf. PaddingFree reports that no padding exists.
type ResolvedPadding struct {
	Layout      LayoutID
	Ranges      []ByteRange
	PaddingFree bool
}

// PaddingOf records the padding ranges of a complete layout. Equality, hash,
// serialization and safe loads must not read these bytes (P24 § 27);
// recording them neither zeroes them nor makes a copy an FFI leak proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 27;
// rules/memory/layout.md — §§ 15(9), 47.3(2)–(3), 47.4(1).
func (r *Resolver) PaddingOf(id LayoutID) (ResolvedPadding, error) {
	layout, ok := r.Layout(id)
	if !ok || !layout.Complete() || layout.SizeBytes == nil || !layout.SizeBytes.IsInt64() {
		return ResolvedPadding{}, fmt.Errorf("padding requires a complete published layout (%s)", layout.Completeness)
	}
	ranges, err := r.padding(layout, 0)
	if err != nil {
		return ResolvedPadding{}, err
	}
	ranges = mergeRanges(ranges)
	return ResolvedPadding{Layout: id, Ranges: ranges, PaddingFree: len(ranges) == 0}, nil
}

// padding returns the padding runs of one layout placed at base.
// Rules: rules/memory/layout.md — §§ 47.3(2)–(3).
func (r *Resolver) padding(layout ResolvedLayout, base int64) ([]ByteRange, error) {
	size := layout.SizeBytes.Int64()
	var out []ByteRange
	gap := func(from, to int64) {
		if to > from {
			out = append(out, ByteRange{Offset: base + from, Length: to - from})
		}
	}
	switch layout.Kind {
	case LayoutRegister: // exact bytes; unused high bits are zero, not padding
		return nil, nil
	case LayoutNamed:
		carrier, _ := r.Layout(layout.Carrier)
		return r.padding(carrier, base)
	case LayoutEnum:
		carrier, _ := r.Layout(layout.Carrier)
		if carrier.Kind != LayoutScalar {
			return r.padding(carrier, base)
		}
		return nil, nil
	case LayoutVariant:
		tag, _ := r.Layout(layout.Fields[0].Layout)
		start, end := size, tag.SizeBytes.Int64()
		for _, variant := range layout.Variants {
			if variant.Payload == 0 {
				continue
			}
			payload, _ := r.Layout(variant.Payload)
			offset := variant.Offset.Int64()
			if offset < start {
				start = offset
			}
			if offset+payload.SizeBytes.Int64() > end {
				end = offset + payload.SizeBytes.Int64()
			}
		}
		if start > end { // no payload variant
			start = end
		}
		gap(tag.SizeBytes.Int64(), start)
		gap(end, size)
		return out, nil
	case LayoutArray:
		element, _ := r.Layout(layout.Element)
		if layout.Count.Sign() == 0 || element.SizeBytes.Sign() == 0 {
			return nil, nil
		}
		stride, err := r.arithmetic.StrideOf(layout.TypeIdentity, element.SizeBytes, element.AlignBytes, new(big.Int))
		if err != nil {
			return nil, err
		}
		inner, err := r.padding(element, 0)
		if err != nil {
			return nil, err
		}
		if extra := stride.Int64() - element.SizeBytes.Int64(); extra > 0 {
			inner = append(inner, ByteRange{Offset: element.SizeBytes.Int64(), Length: extra})
		}
		for _, item := range mergeRanges(inner) {
			if item.Count != nil {
				return nil, fmt.Errorf("padding of %s nests a padded array inside a padded array", layout.TypeIdentity)
			}
			out = append(out, ByteRange{Offset: base + item.Offset, Length: item.Length, Stride: stride.Int64(), Count: new(big.Int).Set(layout.Count)})
		}
		return out, nil
	}
	if len(layout.Fields) == 0 {
		return nil, nil // scalars and atomics: every byte is the value
	}
	if layout.Overlapping {
		// A byte any member covers may be content; only the tail is padding.
		covered := int64(0)
		for _, field := range layout.Fields {
			member, _ := r.Layout(field.Layout)
			covered = max(covered, member.SizeBytes.Int64())
		}
		gap(covered, size)
		return out, nil
	}
	cursor := int64(0)
	for _, field := range layout.Fields {
		fieldLayout, _ := r.Layout(field.Layout)
		offset := field.Offset.Int64()
		gap(cursor, offset)
		inner, err := r.padding(fieldLayout, base+offset)
		if err != nil {
			return nil, err
		}
		out = append(out, inner...)
		if end := offset + fieldLayout.SizeBytes.Int64(); end > cursor {
			cursor = end
		}
	}
	gap(cursor, size)
	return out, nil
}
