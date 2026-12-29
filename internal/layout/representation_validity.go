package layout

import (
	"fmt"
	"math/big"
)

// RepresentationVerdict is the outcome of checking stored bytes against a
// complete layout's representation-validity predicate.
type RepresentationVerdict string

const (
	// RepresentationValid: the bytes are a valid value of the layout.
	RepresentationValid RepresentationVerdict = "valid"
	// RepresentationInvalid: the bytes can never be a value of the layout.
	RepresentationInvalid RepresentationVerdict = "invalid"
	// RepresentationUnproven: validity depends on facts outside the bytes
	// (a named contract, referenced payload bytes, an incomplete layout);
	// a physical load may not treat the bytes as a typed value.
	RepresentationUnproven RepresentationVerdict = "unproven"
)

// RepresentationCheck names the verdict and, when not valid, the first
// deciding path and reason.
type RepresentationCheck struct {
	Verdict RepresentationVerdict
	Path    string
	Reason  string
}

// CheckRepresentation decides whether stored bytes are a valid value of a
// complete layout in the plan's byte order (P24 § 26): bool is 0x00/0x01,
// rune a Unicode scalar value, an integer enum one of its declared values, a
// tagged union a declared tag with only the active payload checked (inactive
// and padding bytes are never interpreted), a string descriptor with a null
// data address only when byte_len is 0. Struct and array padding is ignored.
// Named contracts, referenced payload bytes and string-enum values are
// outside the bytes and leave the verdict unproven, never valid.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 17, 26, 38;
// rules/memory/layout.md — §§ 14, 15(9), 18(5), 20(6), 47.1(1), 47.1(3).
func (r *Resolver) CheckRepresentation(id LayoutID, bytes []byte) RepresentationCheck {
	layout, ok := r.Layout(id)
	if !ok {
		return RepresentationCheck{Verdict: RepresentationUnproven, Reason: "layout is not published"}
	}
	if !layout.Complete() || layout.SizeBytes == nil || !layout.SizeBytes.IsInt64() || layout.SizeBytes.Int64() != int64(len(bytes)) {
		return RepresentationCheck{Verdict: RepresentationUnproven, Path: layout.TypeIdentity, Reason: fmt.Sprintf("needs a complete layout and exactly its size in bytes (%s, size %v, got %d)", layout.Completeness, layout.SizeBytes, len(bytes))}
	}
	return r.checkRepresentation(layout, layout.TypeIdentity, bytes)
}

// CheckZeroRepresentation checks the all-zero bit pattern, so no caller
// assumes zero-filled storage is a valid value (P24 §§ 17, 26).
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 17, 26.
func (r *Resolver) CheckZeroRepresentation(id LayoutID) RepresentationCheck {
	layout, ok := r.Layout(id)
	if !ok || layout.SizeBytes == nil || !layout.SizeBytes.IsInt64() {
		return r.CheckRepresentation(id, nil)
	}
	return r.CheckRepresentation(id, make([]byte, layout.SizeBytes.Int64()))
}

// checkRepresentation dispatches on the published layout kind.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 26.
func (r *Resolver) checkRepresentation(layout ResolvedLayout, path string, bytes []byte) RepresentationCheck {
	switch layout.Kind {
	case LayoutScalar:
		return r.checkScalar(layout, path, bytes)
	case LayoutEnum:
		return r.checkEnum(layout, path, bytes)
	case LayoutRegister:
		return checkRegister(layout, path, bytes)
	case LayoutVariant:
		return r.checkVariant(layout, path, bytes)
	case LayoutArray:
		return r.checkArray(layout, path, bytes)
	case LayoutNamed:
		carrier, _ := r.Layout(layout.Carrier)
		check := r.checkRepresentation(carrier, path, bytes)
		if check.Verdict == RepresentationValid && layout.NamedContract != "" {
			return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "named contract " + layout.NamedContract + " needs P22 validation"}
		}
		return check
	case LayoutStruct, LayoutDescriptor:
		if layout.Overlapping {
			// Any bytes are a C union value; only a member read can be invalid.
			return RepresentationCheck{Verdict: RepresentationValid}
		}
		check := r.checkFields(layout, path, bytes)
		if check.Verdict != RepresentationValid || layout.Kind != LayoutDescriptor {
			return check
		}
		return r.checkDescriptor(layout, path, bytes)
	}
	return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: fmt.Sprintf("%s layouts have no byte-level validity check", layout.Kind)}
}

// checkScalar applies the scalar storage domains of layout.md § 47.1(1).
// Rules: rules/memory/layout.md — § 47.1(1).
func (r *Resolver) checkScalar(layout ResolvedLayout, path string, bytes []byte) RepresentationCheck {
	switch layout.Scalar {
	case ScalarBool:
		if bytes[0] > 1 {
			return RepresentationCheck{Verdict: RepresentationInvalid, Path: path, Reason: fmt.Sprintf("bool byte 0x%02x is neither 0x00 nor 0x01", bytes[0])}
		}
	case ScalarRune:
		value := r.unsigned(bytes).Uint64()
		if value > 0x10FFFF || (value >= 0xD800 && value <= 0xDFFF) {
			return RepresentationCheck{Verdict: RepresentationInvalid, Path: path, Reason: fmt.Sprintf("rune 0x%X is not a Unicode scalar value", value)}
		}
	}
	return RepresentationCheck{Verdict: RepresentationValid}
}

// checkEnum accepts only a declared discriminant of a closed integer enum and
// every value of an open bit-backed enum's bit domain; a string enum's value
// lives in referenced bytes and stays unproven.
// Rules: rules/memory/layout.md — § 14, § 14(3a); rules/declarations/enums.md
// — §§ 10, 14.1.
func (r *Resolver) checkEnum(layout ResolvedLayout, path string, bytes []byte) RepresentationCheck {
	carrier, _ := r.Layout(layout.Carrier)
	if carrier.Kind != LayoutScalar {
		check := r.checkRepresentation(carrier, path, bytes)
		if check.Verdict == RepresentationValid {
			return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "string enum value must be compared with its declared strings"}
		}
		return check
	}
	value := r.unsigned(bytes)
	if layout.OpenBitWidth != 0 {
		// An open bit-backed enum accepts its complete bit domain; carrier
		// bits above N must be zero (layout.md § 14(3a)).
		if value.BitLen() <= int(layout.OpenBitWidth) {
			return RepresentationCheck{Verdict: RepresentationValid}
		}
		return RepresentationCheck{Verdict: RepresentationInvalid, Path: path, Reason: fmt.Sprintf("value %s sets carrier bits above bit[%d] of %s", value, layout.OpenBitWidth, layout.TypeIdentity)}
	}
	if carrier.Scalar == ScalarSigned && len(bytes) > 0 && value.Bit(len(bytes)*8-1) == 1 {
		value.Sub(value, new(big.Int).Lsh(big.NewInt(1), uint(len(bytes)*8)))
	}
	for _, variant := range layout.Variants {
		if variant.Tag != nil && variant.Tag.Cmp(value) == 0 {
			return RepresentationCheck{Verdict: RepresentationValid}
		}
	}
	return RepresentationCheck{Verdict: RepresentationInvalid, Path: path, Reason: fmt.Sprintf("discriminant %s is not a declared value of %s", value, layout.TypeIdentity)}
}

// checkVariant reads the tag, then checks only the active variant's payload;
// inactive payload bytes are never interpreted as another type.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 38;
// rules/memory/layout.md — §§ 15(9), 16(5).
func (r *Resolver) checkVariant(layout ResolvedLayout, path string, bytes []byte) RepresentationCheck {
	tagLayout, _ := r.Layout(layout.Fields[0].Layout)
	tag := r.unsigned(bytes[:tagLayout.SizeBytes.Int64()])
	if !tag.IsInt64() || tag.Int64() >= int64(len(layout.Variants)) {
		return RepresentationCheck{Verdict: RepresentationInvalid, Path: path + ".tag", Reason: fmt.Sprintf("tag %s is not one of the %d declared variants", tag, len(layout.Variants))}
	}
	active := layout.Variants[tag.Int64()]
	if active.Payload == 0 {
		return RepresentationCheck{Verdict: RepresentationValid}
	}
	payload, _ := r.Layout(active.Payload)
	start := active.Offset.Int64()
	return r.checkRepresentation(payload, path+"."+active.Name, bytes[start:start+payload.SizeBytes.Int64()])
}

// checkArray checks every element slot at its exact stride displacement.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 15, 37.
func (r *Resolver) checkArray(layout ResolvedLayout, path string, bytes []byte) RepresentationCheck {
	element, _ := r.Layout(layout.Element)
	size := element.SizeBytes.Int64()
	if size == 0 {
		return r.checkRepresentation(element, path+"[*]", nil)
	}
	stride, err := r.arithmetic.StrideOf(layout.TypeIdentity, element.SizeBytes, element.AlignBytes, new(big.Int))
	if err != nil {
		return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: err.Error()}
	}
	for index := int64(0); index < layout.Count.Int64(); index++ {
		start := index * stride.Int64()
		if check := r.checkRepresentation(element, fmt.Sprintf("%s[%d]", path, index), bytes[start:start+size]); check.Verdict != RepresentationValid {
			return check
		}
	}
	return RepresentationCheck{Verdict: RepresentationValid}
}

// checkFields checks each stored field at its recorded offset; padding bytes
// are not semantic data and are never checked.
// Rules: rules/memory/layout.md — §§ 47.3(2), 47.3(3).
func (r *Resolver) checkFields(layout ResolvedLayout, path string, bytes []byte) RepresentationCheck {
	for _, field := range layout.Fields {
		fieldLayout, _ := r.Layout(field.Layout)
		start := field.Offset.Int64()
		if check := r.checkRepresentation(fieldLayout, path+"."+field.Name, bytes[start:start+fieldLayout.SizeBytes.Int64()]); check.Verdict != RepresentationValid {
			return check
		}
	}
	return RepresentationCheck{Verdict: RepresentationValid}
}

// checkDescriptor applies the selected descriptor invariants: a null data
// address with a nonzero count, a count beyond the extent, len > capacity, a
// backing without an allocator and a null reference address are invalid;
// referenced payload bytes and epoch liveness stay unproven here.
// Rules: rules/memory/layout.md — §§ 20(6), 20(9), 21(6)–(8), 22(6), 23(5), 25(7).
func (r *Resolver) checkDescriptor(layout ResolvedLayout, path string, bytes []byte) RepresentationCheck {
	values := map[string]*big.Int{}
	for _, field := range layout.Fields {
		fieldLayout, _ := r.Layout(field.Layout)
		start := field.Offset.Int64()
		values[field.Name] = r.unsigned(bytes[start : start+fieldLayout.SizeBytes.Int64()])
	}
	invalid := func(field, reason string) RepresentationCheck {
		return RepresentationCheck{Verdict: RepresentationInvalid, Path: path + "." + field, Reason: reason}
	}
	maximum := MaximumExtent(r.plan)
	switch layout.Descriptor {
	case "string", "string-view", "slice":
		count := "byte_len"
		if layout.Descriptor == "slice" {
			count = "len"
		}
		switch {
		case values[count].Sign() == 0:
			return RepresentationCheck{Verdict: RepresentationValid}
		case values["data"].Sign() == 0:
			return invalid("data", fmt.Sprintf("null data address with %s %s", count, values[count]))
		case values[count].Cmp(maximum) > 0:
			return invalid(count, fmt.Sprintf("%s %s exceeds the target maximum extent", count, values[count]))
		}
		if layout.Descriptor != "slice" {
			return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "UTF-8 payload bytes at data are outside the descriptor"}
		}
		return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "element bytes at data are outside the descriptor"}
	case "dynamic-array":
		switch {
		case values["len"].Cmp(values["capacity"]) > 0:
			return invalid("len", fmt.Sprintf("len %s exceeds capacity %s", values["len"], values["capacity"]))
		case values["capacity"].Cmp(maximum) > 0:
			return invalid("capacity", fmt.Sprintf("capacity %s exceeds the target maximum extent", values["capacity"]))
		case values["capacity"].Sign() == 0:
			return RepresentationCheck{Verdict: RepresentationValid}
		case values["data"].Sign() == 0:
			return invalid("data", fmt.Sprintf("null data address with capacity %s", values["capacity"]))
		case values["allocator"].Sign() == 0:
			return invalid("allocator", "backing without an owning allocation context")
		}
		return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "element bytes in the backing are outside the descriptor"}
	case "reference", "interface-view":
		if layout.Descriptor == "interface-view" && values["table"].Sign() == 0 {
			return invalid("table", "null dispatch table address")
		}
		if values["address"].Sign() == 0 {
			return invalid("address", "null reference address")
		}
		if layout.ReferencePolicy == "dynamic-epoch" {
			if values["domain"].Sign() == 0 {
				return invalid("domain", "null invalidation-domain address")
			}
			return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "epoch liveness depends on the domain's current epoch"}
		}
		return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "referent liveness and alignment are proof facts outside the bytes"}
	case "owner":
		switch {
		case values["address"].Sign() == 0:
			return invalid("address", "null Owner payload address (owner.md § 2(6))")
		case values["domain"].Sign() == 0:
			return invalid("domain", "null ArenaDomain address")
		}
		return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "payload initialization and ownership authority are outside the bytes"}
	case "arena":
		switch {
		case values["cursor"].Cmp(values["capacity"]) > 0:
			return invalid("cursor", fmt.Sprintf("cursor %s exceeds capacity %s", values["cursor"], values["capacity"]))
		case values["capacity"].Cmp(maximum) > 0:
			return invalid("capacity", fmt.Sprintf("capacity %s exceeds the target maximum extent", values["capacity"]))
		case values["capacity"].Sign() == 0:
			return RepresentationCheck{Verdict: RepresentationValid}
		case values["base"].Sign() == 0:
			return invalid("base", fmt.Sprintf("null base address with capacity %s", values["capacity"]))
		case values["allocator"].Sign() == 0:
			return invalid("allocator", "backing without an owning or lending allocation context")
		}
		return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "backing bytes and the ArenaDomain record are outside the value"}
	case "callable":
		if values["code"].Sign() == 0 {
			return invalid("code", "null code address")
		}
		return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "the function and its environment are outside the value"}
	case "rawptr", "c-function", "arena-domain":
		// Every address, and every epoch below 2^width, is a valid pattern.
		return RepresentationCheck{Verdict: RepresentationValid}
	}
	return RepresentationCheck{Verdict: RepresentationUnproven, Path: path, Reason: "descriptor family has no byte-level validity check"}
}

// unsigned decodes stored bytes in the plan's byte order.
// Rules: rules/memory/layout.md — § 47.1(1).
func (r *Resolver) unsigned(bytes []byte) *big.Int {
	return unsignedIn(r.plan.Endianness, bytes)
}

// unsignedIn reads bytes as one unsigned integer stored in order.
// Rules: rules/memory/layout.md — §§ 17(7), 26.
func unsignedIn(order Endianness, bytes []byte) *big.Int {
	ordered := append([]byte(nil), bytes...)
	if order != BigEndian {
		for left, right := 0, len(ordered)-1; left < right; left, right = left+1, right-1 {
			ordered[left], ordered[right] = ordered[right], ordered[left]
		}
	}
	return new(big.Int).SetBytes(ordered)
}
