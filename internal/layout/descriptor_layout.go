package layout

import "fmt"

// resolveDescriptor resolves the selected descriptor families on hosted,
// freestanding and rtos plans, each placed natively in declared field order
// with backing storage never part of the size:
//   - string and StringView {data, byte_len} (layout.md § 20(6)-(9));
//   - unit-dimension {axes, byte_len, axis_count} (§ 20(10));
//   - slice {data, len} (§ 21(6)); a dynamic-epoch slice stays unsupported
//     until MD-167;
//   - dynamic-array {data, len, capacity, allocator} (§ 21(7));
//   - reference: proven {address}, dynamic-epoch {address, domain, epoch}
//     with the plan's logical epoch width (§ 22(6));
//   - interface-view: the reference it borrows through, then {table}
//     (interfaces.md § 7.2(1));
//   - owner (Owner/PreparedOwner) {address, domain} (§ 25(7));
//   - arena {base, cursor, capacity, allocator} and the ArenaDomain record
//     {epoch} with the plan's logical epoch width (§ 21(8));
//   - callable {code, environment} (§ 23A);
//   - c-function: one code address, null included (abi.md § 22);
//   - rawptr: the data address, or exactly a plan address domain's width
//     (§ 23(5)).
//
// Every other family, an unselected reference policy and another profile
// stay unsupported; nothing is guessed or truncated.
// Rules: rules/memory/layout.md — §§ 20(2)–(9), 21(2)–(8), 22(6), 23(5), 25(7);
// rules/declarations/interfaces.md — § 7.2.
func (r *Resolver) resolveDescriptor(base ResolvedLayout, key string, requirement LayoutRequirement) LayoutID {
	base.Descriptor = requirement.Descriptor
	family := requirement.Descriptor
	if family == "" {
		family = "unselected"
	}
	if r.plan.Profile != "hosted" && r.plan.Profile != "freestanding" && r.plan.Profile != "rtos" {
		base.Completeness, base.Missing = LayoutUnsupported, []string{fmt.Sprintf("%s descriptor on profile %q (layout.md §§ 20(2), 21(4): no recorded plan descriptor)", family, r.plan.Profile)}
		return r.publish(base, key)
	}
	width := r.plan.PointerWidthBits
	address := LayoutRequirement{TypeIdentity: fmt.Sprintf("address%d", width), Kind: LayoutScalar, Scalar: ScalarAddress}
	index := LayoutRequirement{TypeIdentity: fmt.Sprintf("uint%d", width), Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: width}
	field := func(name string, requirement LayoutRequirement) FieldRequirement {
		return FieldRequirement{Name: name, Requirement: requirement}
	}
	switch requirement.Descriptor {
	case "string":
		base.Provenance = "string descriptor {data, byte_len} (layout.md § 20(6))"
		base.ValidBitPattern = "byte_len payload bytes of UTF-8 at data; data is never read when byte_len is 0"
		return r.resolveAggregate(base, key, []FieldRequirement{field("data", address), field("byte_len", index)},
			"string descriptor placement (layout.md § 20(6))")
	case "string-view":
		base.Provenance = "StringView descriptor {data, byte_len} (layout.md § 20(9))"
		base.ValidBitPattern = "byte_len UTF-8 bytes of a valid view at data; data is never read when byte_len is 0"
		return r.resolveAggregate(base, key, []FieldRequirement{field("data", address), field("byte_len", index)},
			"StringView descriptor placement (layout.md § 20(9))")
	case "unit-dimension":
		word := LayoutRequirement{TypeIdentity: "uint64", Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: 64}
		base.Provenance = "UnitDimension value {axes, byte_len, axis_count} (layout.md § 20(10))"
		base.ValidBitPattern = "byte_len bytes of the canonical axis mapping in immutable static data at axes; null when byte_len is 0"
		return r.resolveAggregate(base, key, []FieldRequirement{field("axes", address), field("byte_len", word), field("axis_count", word)},
			"UnitDimension placement (layout.md § 20(10))")
	case "owner":
		base.Provenance = "Owner descriptor {address, domain} (layout.md § 25(7))"
		base.ValidBitPattern = "non-null payload address in the backing of the non-null ArenaDomain at domain"
		return r.resolveAggregate(base, key, []FieldRequirement{field("address", address), field("domain", address)},
			"Owner descriptor placement (layout.md § 25(7))")
	case "arena":
		base.Provenance = "Arena value {base, cursor, capacity, allocator} (layout.md § 21(8))"
		base.ValidBitPattern = "cursor <= capacity; capacity usable bytes at base owned or lent through allocator; base is never dereferenced when capacity is 0"
		return r.resolveAggregate(base, key, []FieldRequirement{field("base", address), field("cursor", index), field("capacity", index), field("allocator", address)},
			"Arena value placement (layout.md § 21(8))")
	case "arena-domain":
		epochBits := r.plan.References.EpochBits()
		epoch := LayoutRequirement{TypeIdentity: fmt.Sprintf("uint%d", epochBits), Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: epochBits}
		base.Provenance = fmt.Sprintf("ArenaDomain record {epoch:uint%d} at the start of the backing (layout.md § 21(8))", epochBits)
		base.ValidBitPattern = "the domain's current epoch"
		return r.resolveAggregate(base, key, []FieldRequirement{field("epoch", epoch)},
			"ArenaDomain record placement (layout.md § 21(8))")
	case "slice":
		base.ReferencePolicy = requirement.ReferencePolicy
		if requirement.ReferencePolicy == ReferencePolicyDynamicEpoch {
			// Where the domain and expected epoch of an Arena-backed slice
			// live is open (MD-167); the {data, len} shape is not widened.
			base.Completeness, base.Missing = LayoutUnsupported, []string{"dynamic-epoch slice: placement of domain and epoch is undecided (MD-167)"}
			return r.publish(base, key)
		}
		base.Provenance = "slice descriptor {data, len} (layout.md § 21(6))"
		base.ValidBitPattern = "len elements at data; data is never dereferenced when len is 0"
		return r.resolveAggregate(base, key, []FieldRequirement{field("data", address), field("len", index)},
			"slice descriptor placement (layout.md § 21(6))")
	case "dynamic-array":
		base.Provenance = "dynamic-array descriptor {data, len, capacity, allocator} (layout.md § 21(7))"
		base.ValidBitPattern = "len <= capacity; capacity elements of backing at data owned through allocator; data is never dereferenced when capacity is 0"
		return r.resolveAggregate(base, key, []FieldRequirement{field("data", address), field("len", index), field("capacity", index), field("allocator", address)},
			"dynamic-array descriptor placement (layout.md § 21(7))")
	case "reference":
		base.ReferencePolicy = requirement.ReferencePolicy
		switch requirement.ReferencePolicy {
		case "proven":
			base.Provenance = "proven reference {address} (layout.md § 22(2), § 22(6))"
			base.ValidBitPattern = "a non-null, aligned address of a live referent"
			return r.resolveAggregate(base, key, []FieldRequirement{field("address", address)},
				"proven reference placement (layout.md § 22(6))")
		case "dynamic-epoch":
			epochBits := r.plan.References.EpochBits()
			epoch := LayoutRequirement{TypeIdentity: fmt.Sprintf("uint%d", epochBits), Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: epochBits}
			base.Provenance = fmt.Sprintf("dynamic epoch reference {address, domain, epoch:uint%d} (layout.md § 22(6))", epochBits)
			base.ValidBitPattern = "non-null address and domain; usable only while the domain's current epoch equals epoch"
			return r.resolveAggregate(base, key, []FieldRequirement{field("address", address), field("domain", address), field("epoch", epoch)},
				"dynamic epoch reference placement (layout.md § 22(6))")
		}
		base.Completeness, base.Missing = LayoutUnsupported, []string{fmt.Sprintf("reference representation policy %q is not selected for this reference (layout.md § 22(6))", requirement.ReferencePolicy)}
	case "interface-view":
		// The reference keeps its own representation; the dispatch table's
		// address follows it (interfaces.md § 7.2(1)).
		base.ReferencePolicy = requirement.ReferencePolicy
		fields := []FieldRequirement{field("address", address)}
		switch requirement.ReferencePolicy {
		case ReferencePolicyProven:
			base.Provenance = "interface view {address, table} (interfaces.md § 7.2(1))"
			base.ValidBitPattern = "a non-null, aligned address of a live object and the dispatch table of its conformance"
		case ReferencePolicyDynamicEpoch:
			epochBits := r.plan.References.EpochBits()
			epoch := LayoutRequirement{TypeIdentity: fmt.Sprintf("uint%d", epochBits), Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: epochBits}
			fields = append(fields, field("domain", address), field("epoch", epoch))
			base.Provenance = fmt.Sprintf("dynamic epoch interface view {address, domain, epoch:uint%d, table} (interfaces.md § 7.2(1))", epochBits)
			base.ValidBitPattern = "non-null address, domain and table; usable only while the domain's current epoch equals epoch"
		default:
			base.Completeness, base.Missing = LayoutUnsupported, []string{fmt.Sprintf("reference representation policy %q is not selected for this interface view (layout.md § 22(6))", requirement.ReferencePolicy)}
			return r.publish(base, key)
		}
		return r.resolveAggregate(base, key, append(fields, field("table", address)), "interface view placement (interfaces.md § 7.2(1))")
	case "callable":
		base.Provenance = "function value {code, environment} (layout.md § 23A)"
		base.ValidBitPattern = "the non-null code address of a function of the callable type, and the environment it was made with; null without captures"
		return r.resolveAggregate(base, key, []FieldRequirement{field("code", address), field("environment", address)}, "function value placement (layout.md § 23A)")
	case "c-function":
		base.Provenance = "C function pointer: one code address of the target (ffi.md § 24; abi.md § 22)"
		base.ValidBitPattern = "null or the address of a C function"
		return r.resolveAggregate(base, key, []FieldRequirement{field("address", address)}, "C function-pointer placement (abi.md § 22)")
	case "rawptr":
		base.AddressDomain = requirement.AddressDomain
		base.ValidBitPattern = "any address bit pattern"
		if requirement.AddressDomain == "" {
			base.Provenance = "RawPtr in the default data address space (layout.md § 23(5))"
			return r.resolveAggregate(base, key, []FieldRequirement{field("address", address)}, "RawPtr placement (layout.md § 23(5))")
		}
		for _, domain := range r.plan.AddressDomains {
			if domain.Identity != requirement.AddressDomain {
				continue
			}
			switch domain.AddressBits {
			case 8, 16, 32, 64, 128, 256:
				storage := LayoutRequirement{TypeIdentity: fmt.Sprintf("uint%d", domain.AddressBits), Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: domain.AddressBits}
				base.Provenance = fmt.Sprintf("RawPtr in address domain %s, %d-bit addresses (layout.md § 23(5))", domain.Identity, domain.AddressBits)
				return r.resolveAggregate(base, key, []FieldRequirement{field("address", storage)}, "RawPtr placement (layout.md § 23(5))")
			}
			base.Completeness, base.Missing = LayoutUnsupported, []string{fmt.Sprintf("address domain %s has %d-bit addresses with no integer storage representation; never truncated or widened (layout.md § 23(5))", domain.Identity, domain.AddressBits)}
			return r.publish(base, key)
		}
		base.Completeness, base.Missing = LayoutUnsupported, []string{fmt.Sprintf("address domain %q is not supplied by the plan (layout.md § 23(5))", requirement.AddressDomain)}
	default:
		base.Completeness, base.Missing = LayoutUnsupported, []string{fmt.Sprintf("%s descriptor representation (later P24 stage)", family)}
	}
	return r.publish(base, key)
}
