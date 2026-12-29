package layout

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// resolveEnum reuses an ordinary closed enum's selected integer storage, also
// through a named integer carrier, while preserving nominal
// identity, aliases and the exact declared validity domain.
// Payload enums require their own representation contract; bit-backed and
// string-backed enums have theirs below.
// Rules: rules/memory/layout.md — §§14(1)–(6),18,31(2),47.1(3);
// rules/declarations/enums.md — §§14.1,19 "Lowering requirements".
func (r *Resolver) resolveEnum(base ResolvedLayout, key string, requirement LayoutRequirement) LayoutID {
	if requirement.EnumBitWidth != 0 {
		return r.resolveBitEnum(base, key, requirement)
	}
	carrier := requirement.Carrier
	if carrier != nil && carrier.Kind == LayoutDescriptor && carrier.Descriptor == "string" {
		return r.resolveStringEnum(base, key, requirement)
	}
	// A named integer carrier is its base integer storage (layout.md §§
	// 14(1), 18). Sema has already proven every declared value against the
	// carrier's contracts (S1068), so the closed declared values stay the
	// exact validity and the contract adds no other bit pattern.
	for carrier != nil && carrier.Kind == LayoutNamed {
		carrier = carrier.Carrier
	}
	if carrier == nil || carrier.Kind != LayoutScalar || (carrier.Scalar != ScalarSigned && carrier.Scalar != ScalarUnsigned && carrier.Scalar != ScalarByte) {
		base.Completeness, base.Missing = LayoutUnsupported, []string{"enum without a selected primitive integer carrier (P24 enum representation)"}
		return r.publish(base, key)
	}
	storage := r.child(key, *carrier)
	if id, done := r.memo[key]; done {
		return id
	}
	base.Carrier = storage.ID
	if !storage.Complete() {
		base.Completeness, base.Missing = storage.Completeness, append([]string(nil), storage.Missing...)
		return r.publish(base, key)
	}
	width := carrier.WidthBits
	if carrier.TargetSized {
		width = r.plan.PointerWidthBits
	}
	if carrier.Scalar == ScalarByte {
		width = 8
	}
	minimum, maximum := new(big.Int), new(big.Int).Lsh(big.NewInt(1), uint(width))
	if carrier.Scalar == ScalarSigned {
		maximum.Rsh(maximum, 1)
		minimum.Neg(maximum)
	}
	maximum.Sub(maximum, big.NewInt(1))
	values, seen, names := []string{}, map[string]bool{}, map[string]bool{}
	for index, member := range requirement.EnumMembers {
		if member.Name == "" || names[member.Name] || member.Value == nil || member.Value.Cmp(minimum) < 0 || member.Value.Cmp(maximum) > 0 {
			base.Completeness, base.Missing = LayoutInvalid, []string{fmt.Sprintf("enum member %q is missing, duplicated or outside selected %d-bit carrier", member.Name, width)}
			return r.publish(base, key)
		}
		names[member.Name] = true
		value := member.Value.String()
		if !seen[value] {
			seen[value] = true
			values = append(values, value)
		}
		base.Variants = append(base.Variants, ResolvedVariantLayout{Index: index, Name: member.Name, Tag: new(big.Int).Set(member.Value)})
	}
	base.SizeBytes, base.AlignBytes = new(big.Int).Set(storage.SizeBytes), new(big.Int).Set(storage.AlignBytes)
	base.Completeness = LayoutComplete
	base.ValidBitPattern = "closed enum values {" + strings.Join(values, ",") + "}"
	base.Provenance = "enum over " + storage.TypeIdentity + " (layout.md §14)"
	if requirement.EnumOpen {
		base.OpenBitWidth = width
		base.ValidBitPattern = "every value of " + storage.TypeIdentity
		base.Provenance = "C enum over " + storage.TypeIdentity + " (ffi.md § 19)"
	}
	return r.publish(base, key)
}

// resolveStringEnum reuses the canonical string descriptor for a
// string-backed enum while keeping its nominal identity and the closed set
// of declared string values (aliases share one value) as its validity; no
// integer tag is invented. Members carry no integer tag.
// Rules: rules/memory/layout.md — §§ 14(4)–(5), 20(6);
// rules/declarations/enums.md — § 19 "Lowering requirements".
func (r *Resolver) resolveStringEnum(base ResolvedLayout, key string, requirement LayoutRequirement) LayoutID {
	storage := r.child(key, *requirement.Carrier)
	if id, done := r.memo[key]; done {
		return id
	}
	base.Carrier = storage.ID
	if !storage.Complete() {
		base.Completeness, base.Missing = storage.Completeness, append([]string(nil), storage.Missing...)
		return r.publish(base, key)
	}
	values, seen, names := []string{}, map[string]bool{}, map[string]bool{}
	for index, member := range requirement.EnumMembers {
		if member.Name == "" || names[member.Name] || member.Text == nil {
			base.Completeness, base.Missing = LayoutInvalid, []string{fmt.Sprintf("string enum member %q is missing, duplicated or has no string value", member.Name)}
			return r.publish(base, key)
		}
		names[member.Name] = true
		if !seen[*member.Text] {
			seen[*member.Text] = true
			values = append(values, strconv.Quote(*member.Text))
		}
		base.Variants = append(base.Variants, ResolvedVariantLayout{Index: index, Name: member.Name})
	}
	base.SizeBytes, base.AlignBytes = new(big.Int).Set(storage.SizeBytes), new(big.Int).Set(storage.AlignBytes)
	base.Fields = storage.clone().Fields
	base.Completeness = LayoutComplete
	base.ValidBitPattern = "string descriptor holding one of {" + strings.Join(values, ",") + "}"
	base.Provenance = "string enum over the string descriptor (enums.md § 19)"
	return r.publish(base, key)
}

// bitEnumStorageWidths are the unsigned storages a bit-backed enum may
// select, smallest first (layout.md § 14(3a)).
var bitEnumStorageWidths = []uint16{8, 16, 32, 64, 128, 256}

// resolveBitEnum stores a bit-backed enum `enum E bit[N]` outside a register
// layout in the smallest unsigned integer storage of 8..256 bits holding N
// bits, with that storage's size and alignment. The value occupies the low N
// bits and the carrier bits above N are zero, so the valid bit patterns are
// the complete open domain 0 ..= 2^N - 1, not only the declared members;
// every declared member value must lie in that domain.
// Rules: rules/memory/layout.md — § 14(3), (3a); rules/declarations/enums.md
// — §§ 10, 14.1.
func (r *Resolver) resolveBitEnum(base ResolvedLayout, key string, requirement LayoutRequirement) LayoutID {
	n := requirement.EnumBitWidth
	var width uint16
	for _, candidate := range bitEnumStorageWidths {
		if candidate >= n {
			width = candidate
			break
		}
	}
	if width == 0 {
		base.Completeness, base.Missing = LayoutInvalid, []string{fmt.Sprintf("bit-backed enum width %d exceeds the 256-bit maximum (enums.md § 3)", n)}
		return r.publish(base, key)
	}
	storage := r.child(key, LayoutRequirement{TypeIdentity: "uint" + strconv.Itoa(int(width)), Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: width})
	if id, done := r.memo[key]; done {
		return id
	}
	base.Carrier = storage.ID
	if !storage.Complete() {
		base.Completeness, base.Missing = storage.Completeness, append([]string(nil), storage.Missing...)
		return r.publish(base, key)
	}
	maximum := new(big.Int).Lsh(big.NewInt(1), uint(n))
	maximum.Sub(maximum, big.NewInt(1))
	names := map[string]bool{}
	for index, member := range requirement.EnumMembers {
		if member.Name == "" || names[member.Name] || member.Value == nil || member.Value.Sign() < 0 || member.Value.Cmp(maximum) > 0 {
			base.Completeness, base.Missing = LayoutInvalid, []string{fmt.Sprintf("enum member %q is missing, duplicated or outside bit[%d]", member.Name, n)}
			return r.publish(base, key)
		}
		names[member.Name] = true
		base.Variants = append(base.Variants, ResolvedVariantLayout{Index: index, Name: member.Name, Tag: new(big.Int).Set(member.Value)})
	}
	base.SizeBytes, base.AlignBytes = new(big.Int).Set(storage.SizeBytes), new(big.Int).Set(storage.AlignBytes)
	base.Completeness, base.OpenBitWidth = LayoutComplete, n
	base.ValidBitPattern = fmt.Sprintf("open bit[%d] values 0..%s in the low %d bits; carrier bits above %d are zero", n, maximum.String(), n, n)
	base.Provenance = fmt.Sprintf("bit[%d] enum over %s (layout.md §14(3a))", n, storage.TypeIdentity)
	return r.publish(base, key)
}
