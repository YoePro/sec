package layout

import (
	"fmt"
	"math/big"
	"sort"
)

// LoadAdmission states what a load of arbitrary stored bytes as a typed value
// needs (P24 § 26): nothing, a byte-level validation (CheckRepresentation can
// decide it), or a proof fact that lives outside the bytes.
type LoadAdmission string

const (
	// LoadTrivial: every bit pattern of the semantic bytes is a valid value.
	LoadTrivial LoadAdmission = "trivial"
	// LoadValidate: validity is decidable from the bytes alone.
	LoadValidate LoadAdmission = "validate"
	// LoadProof: validity needs a proof or fact outside the bytes.
	LoadProof LoadAdmission = "proof"
)

// Validity obligations. Byte-checkable ones end in neither "-proof" nor a
// named contract; the others require facts outside the stored bytes.
const (
	ObligationBoolDomain           = "bool-domain"
	ObligationRuneDomain           = "rune-domain"
	ObligationEnumDiscriminant     = "enum-discriminant"
	ObligationRegisterUnusedBits   = "register-unused-bits"
	ObligationActiveVariant        = "active-variant"
	ObligationDescriptorInvariant  = "descriptor-invariant"
	ObligationUTF8Payload          = "utf8-payload-proof"
	ObligationElementBacking       = "element-backing-proof"
	ObligationReferenceLiveness    = "reference-liveness-proof"
	ObligationReferenceAlignment   = "reference-alignment-proof"
	ObligationReferenceProvenance  = "reference-provenance-proof"
	ObligationReferenceEpoch       = "reference-epoch-proof"
	ObligationOwnerAuthority       = "owner-authority-proof"
	ObligationStringEnumValue      = "string-enum-value-proof"
	ObligationAtomicStorage        = "atomic-storage-proof"
	obligationNamedContractPrefix  = "named-contract:"
	obligationUncheckedFamilyProof = "descriptor-family-proof"
)

// ByteRange is a run of semantic bytes, repeated Count times at Stride when
// Count is set (fixed arrays are never expanded element by element).
type ByteRange struct {
	Offset int64
	Length int64
	Stride int64
	Count  *big.Int
}

// ResolvedValidity is the representation-validity record of one complete
// layout, kept separate from its physical shape (P24-28): the bytes that
// carry semantic data (padding is absent), the variant payload areas whose
// meaning depends on the active tag, the sorted obligations, the storage
// alignment a load relies on, and the resulting load admission.
type ResolvedValidity struct {
	Layout           LayoutID
	Admission        LoadAdmission
	Obligations      []string
	Alignment        *big.Int
	Initialized      []ByteRange
	VariantDependent []ByteRange
}

// ValidityOf derives the validity record of a complete published layout.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 17, 26, 27, 38;
// rules/memory/layout.md — §§ 14, 15(9), 18(5), 20(6)–(9), 21(6)–(7),
// 22(6), 25(7), 47.1(1), 47.3(2)–(3).
func (r *Resolver) ValidityOf(id LayoutID) (ResolvedValidity, error) {
	layout, ok := r.Layout(id)
	if !ok || !layout.Complete() || layout.SizeBytes == nil || !layout.SizeBytes.IsInt64() {
		return ResolvedValidity{}, fmt.Errorf("validity requires a complete published layout (%s)", layout.Completeness)
	}
	collector := validityCollector{resolver: r, obligations: map[string]bool{}}
	if err := collector.visit(layout, 0); err != nil {
		return ResolvedValidity{}, err
	}
	result := ResolvedValidity{Layout: id, Alignment: new(big.Int).Set(layout.AlignBytes),
		Initialized: mergeRanges(collector.initialized), VariantDependent: mergeRanges(collector.variant)}
	result.Admission = LoadTrivial
	for obligation := range collector.obligations {
		result.Obligations = append(result.Obligations, obligation)
		if proofObligation(obligation) {
			result.Admission = LoadProof
		} else if result.Admission == LoadTrivial {
			result.Admission = LoadValidate
		}
	}
	sort.Strings(result.Obligations)
	return result, nil
}

// proofObligation reports an obligation that the stored bytes cannot decide.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 26.
func proofObligation(obligation string) bool {
	return len(obligation) > 6 && obligation[len(obligation)-6:] == "-proof" ||
		len(obligation) > len(obligationNamedContractPrefix) && obligation[:len(obligationNamedContractPrefix)] == obligationNamedContractPrefix
}

// validityCollector accumulates ranges and obligations over a layout tree.
type validityCollector struct {
	resolver    *Resolver
	obligations map[string]bool
	initialized []ByteRange
	variant     []ByteRange
}

// visit records one layout placed at base.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 26.
func (c *validityCollector) visit(layout ResolvedLayout, base int64) error {
	size := layout.SizeBytes.Int64()
	switch layout.Kind {
	case LayoutScalar:
		if len(layout.Fields) > 0 { // decimal carriers
			return c.fields(layout, base)
		}
		switch layout.Scalar {
		case ScalarBool:
			c.obligations[ObligationBoolDomain] = true
		case ScalarRune:
			c.obligations[ObligationRuneDomain] = true
		}
		c.add(base, size)
	case LayoutRegister:
		if layout.OpenBitWidth%8 != 0 {
			c.obligations[ObligationRegisterUnusedBits] = true
		}
		c.add(base, size)
	case LayoutStruct:
		if layout.Overlapping {
			// No member is known to be the stored one, so the union itself puts
			// no obligation on its bytes; reading a member does.
			c.variant = append(c.variant, ByteRange{Offset: base, Length: size})
			return nil
		}
		return c.fields(layout, base)
	case LayoutEnum:
		carrier, _ := c.resolver.Layout(layout.Carrier)
		if carrier.Kind != LayoutScalar {
			c.obligations[ObligationStringEnumValue] = true
			return c.visit(carrier, base)
		}
		if int64(layout.OpenBitWidth) != size*8 {
			c.obligations[ObligationEnumDiscriminant] = true
		}
		c.add(base, size)
	case LayoutNamed:
		if layout.NamedContract != "" {
			c.obligations[obligationNamedContractPrefix+layout.NamedContract] = true
		}
		carrier, _ := c.resolver.Layout(layout.Carrier)
		return c.visit(carrier, base)
	case LayoutVariant:
		c.obligations[ObligationActiveVariant] = true
		tag, _ := c.resolver.Layout(layout.Fields[0].Layout)
		c.add(base, tag.SizeBytes.Int64())
		var start, end int64 = -1, 0
		for _, variant := range layout.Variants {
			if variant.Payload == 0 {
				continue
			}
			payload, _ := c.resolver.Layout(variant.Payload)
			// Payload obligations apply when that variant is active.
			nested := validityCollector{resolver: c.resolver, obligations: c.obligations}
			if err := nested.visit(payload, 0); err != nil {
				return err
			}
			offset := base + variant.Offset.Int64()
			if start < 0 || offset < start {
				start = offset
			}
			if offset+payload.SizeBytes.Int64() > end {
				end = offset + payload.SizeBytes.Int64()
			}
		}
		if start >= 0 && end > start {
			c.variant = append(c.variant, ByteRange{Offset: start, Length: end - start})
		}
	case LayoutArray:
		element, _ := c.resolver.Layout(layout.Element)
		if layout.Count.Sign() == 0 || element.SizeBytes.Sign() == 0 {
			return c.visit(element, base) // obligations only; no bytes
		}
		stride, err := c.resolver.arithmetic.StrideOf(layout.TypeIdentity, element.SizeBytes, element.AlignBytes, new(big.Int))
		if err != nil {
			return err
		}
		inner := validityCollector{resolver: c.resolver, obligations: c.obligations}
		if err := inner.visit(element, 0); err != nil {
			return err
		}
		ranges := mergeRanges(inner.initialized)
		if len(ranges) == 1 && ranges[0].Count == nil && ranges[0].Offset == 0 && ranges[0].Length == stride.Int64() {
			c.add(base, size) // a padding-free element makes the whole array semantic
		} else {
			for _, item := range ranges {
				if item.Count != nil {
					return fmt.Errorf("validity mask of %s nests a padded array inside a padded array", layout.TypeIdentity)
				}
				c.initialized = append(c.initialized, ByteRange{Offset: base + item.Offset, Length: item.Length, Stride: stride.Int64(), Count: new(big.Int).Set(layout.Count)})
			}
		}
		for _, item := range mergeRanges(inner.variant) {
			c.variant = append(c.variant, ByteRange{Offset: base + item.Offset, Length: item.Length, Stride: stride.Int64(), Count: new(big.Int).Set(layout.Count)})
		}
	case LayoutDescriptor:
		if err := c.fields(layout, base); err != nil {
			return err
		}
		switch layout.Descriptor {
		case "string", "string-view":
			c.obligations[ObligationDescriptorInvariant] = true
			c.obligations[ObligationUTF8Payload] = true
		case "slice":
			c.obligations[ObligationDescriptorInvariant] = true
			c.obligations[ObligationElementBacking] = true
		case "dynamic-array":
			c.obligations[ObligationDescriptorInvariant] = true
			c.obligations[ObligationElementBacking] = true
		case "reference", "interface-view":
			c.obligations[ObligationDescriptorInvariant] = true
			c.obligations[ObligationReferenceLiveness] = true
			c.obligations[ObligationReferenceAlignment] = true
			c.obligations[ObligationReferenceProvenance] = true
			if layout.ReferencePolicy == ReferencePolicyDynamicEpoch {
				c.obligations[ObligationReferenceEpoch] = true
			}
		case "callable":
			c.obligations[ObligationDescriptorInvariant] = true
		case "owner":
			c.obligations[ObligationDescriptorInvariant] = true
			c.obligations[ObligationOwnerAuthority] = true
		case "arena":
			c.obligations[ObligationDescriptorInvariant] = true
			c.obligations[ObligationElementBacking] = true
		case "rawptr", "c-function", "arena-domain":
		default:
			c.obligations[obligationUncheckedFamilyProof] = true
		}
	default:
		c.obligations[ObligationAtomicStorage] = true
		c.add(base, size)
	}
	return nil
}

// fields visits each stored field at its recorded offset.
// Rules: rules/memory/layout.md — §§ 47.3(2)–(3).
func (c *validityCollector) fields(layout ResolvedLayout, base int64) error {
	for _, field := range layout.Fields {
		fieldLayout, _ := c.resolver.Layout(field.Layout)
		if err := c.visit(fieldLayout, base+field.Offset.Int64()); err != nil {
			return err
		}
	}
	return nil
}

// add records a semantic byte run; zero-sized runs carry no bytes.
// Rules: rules/memory/layout.md — § 47.3(3).
func (c *validityCollector) add(offset, length int64) {
	if length > 0 {
		c.initialized = append(c.initialized, ByteRange{Offset: offset, Length: length})
	}
}

// mergeRanges sorts runs and joins adjacent unrepeated ones.
// Rules: rules/memory/layout.md — § 47.3(2).
func mergeRanges(ranges []ByteRange) []ByteRange {
	sort.SliceStable(ranges, func(i, j int) bool { return ranges[i].Offset < ranges[j].Offset })
	var out []ByteRange
	for _, item := range ranges {
		if last := len(out) - 1; last >= 0 && item.Count == nil && out[last].Count == nil && out[last].Offset+out[last].Length >= item.Offset {
			if end := item.Offset + item.Length; end > out[last].Offset+out[last].Length {
				out[last].Length = end - out[last].Offset
			}
			continue
		}
		out = append(out, item)
	}
	return out
}
