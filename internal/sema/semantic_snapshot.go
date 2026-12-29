package sema

import (
	"slices"
	"strings"
)

// semanticSnapshotType retains structural type capabilities for post-Sema
// consumers while recursively detaching mutable slices and pointers from
// Analyzer-owned state. Named recursive edges widen to their scalar surface.
//
// Rules:
//   - rules/compiler/compiler_analysis.md — immutable analysis results
//   - rules/analysis/closure_analysis.md — "CapturedType"
//   - rules/analysis/parameter_usage_analysis.md — "Function summaries"
func semanticSnapshotType(typ Type) Type {
	return semanticSnapshotTypeSeen(typ, map[string]bool{})
}

func semanticSnapshotTypeSeen(typ Type, seen map[string]bool) Type {
	result := escapeSnapshotType(typ)
	// `Box[int].Mark` is told from `Box.Mark[int]` by whose arguments they are
	// (generics.md § 23A).
	result.OwnerArguments = slices.Clone(typ.OwnerArguments)
	// Associated-value enums retain their source category and closed variant
	// names in post-Sema facts, rather than becoming an anonymous union.
	// Rules: rules/concurrency/atomics.md — §§6,17,46(3–4).
	result.AssociatedEnum = typ.AssociatedEnum
	result.ErrorAssignable = typ.ErrorAssignable
	result.EnumValues = append([]string(nil), typ.EnumValues...)
	// Case values and bit-backed width let Semantic IR define an enum first
	// reached through a generic argument (monomorphization.md § 9.1). Other
	// types' BitWidth depends on the selected target and stays out of the
	// target-independent snapshot. A c:: scalar is the exception: the selected
	// C data model gives it its width, and `T = c::int` inside a
	// specialization must be the same type as c::int outside it.
	// Rules: rules/platform/ffi.md — § 5; rules/platform/abi.md — § 19.
	if typ.Kind == EnumType || typ.Intrinsic && strings.HasPrefix(typ.Name, "c::") {
		result.BitWidth, result.FloatBits = typ.BitWidth, typ.FloatBits
	}
	if typ.EnumConsts != nil {
		result.EnumConsts = make(map[string]EnumValue, len(typ.EnumConsts))
		for name, constant := range typ.EnumConsts {
			constant.Value = cloneConversionInteger(constant.Value)
			if constant.StringValue != nil {
				value := *constant.StringValue
				constant.StringValue = &value
			}
			result.EnumConsts[name] = constant
		}
	}
	result.EnumDefault = typ.EnumDefault
	result.ForeignABI, result.ForeignIncomplete, result.ForeignUnion = typ.ForeignABI, typ.ForeignIncomplete, typ.ForeignUnion
	result.UnnamedBitfields = slices.Clone(typ.UnnamedBitfields)
	result.UnionDefault = typ.UnionDefault
	result.DeclarationToken = typ.DeclarationToken
	// Bounded collection arguments are part of structural type identity, not
	// declaration bodies. Preserve them for map component and source facts.
	// Rules: rules/collections/collections.md — §§13.1,14.1,15.1.
	result.ConstArgs = append([]int64(nil), typ.ConstArgs...)
	result.ReferenceOriginAlternatives = append([]ReferenceOriginAlternative(nil), typ.ReferenceOriginAlternatives...)
	// rules/memory/destruction.md §§3.3(2), 15: post-Sema policy must
	// retain an explicit lifecycle contract even at a recursive type edge.
	result.CustomFree = typ.CustomFree
	// A constrained type reached only through a receiver or place fact keeps
	// its contracts: every consumer checks the same values (contracts.md § 13).
	result.Contracts = snapshotContracts(typ.Contracts)
	key := ""
	if typ.Named && typ.Name != "" {
		// Box[Box[int]] contains two distinct finite instances, not a
		// recursive edge merely because they share a declaration name.
		// Rules: rules/declarations/generics.md — §§4,24–26.
		key = canonicalTypeIdentity(typ)
		if seen[key] {
			return result
		}
		seen[key] = true
		defer delete(seen, key)
	}
	// Named aggregate carriers are structural facts too; losing this edge
	// turns a named fixed-array default into an unresolved scalar base.
	// Rules: rules/types/types.md — Named types; P19 §76.
	if typ.NamedBase != nil {
		base := semanticSnapshotTypeSeen(*typ.NamedBase, seen)
		result.NamedBase = &base
	}
	result.FixedNamedArguments = typ.FixedNamedArguments
	if typ.Element != nil {
		element := semanticSnapshotTypeSeen(*typ.Element, seen)
		result.Element = &element
	}
	if typ.Kind == FunctionType || typ.Kind == ForeignFunctionType {
		// Callable signatures are semantic type facts, not mutable declaration
		// bodies. Keep argument modes independent of environment authority.
		// Rules: rules/declarations/lambda-functions.md — §11; cancellation.md — §24A(7).
		result.FunctionCapability = typ.FunctionCapability
		result.FunctionEnvironmentMoveOnly = typ.FunctionEnvironmentMoveOnly
		result.FunctionVariadic = typ.FunctionVariadic
		result.FunctionCVariadic = typ.FunctionCVariadic
		result.FunctionParameterConsuming = slices.Clone(typ.FunctionParameterConsuming)
		result.FunctionRequirements = slices.Clone(typ.FunctionRequirements)
		result.FunctionRequirementBody = typ.FunctionRequirementBody
		result.FunctionGuarantees = typ.FunctionGuarantees
		result.FunctionEffectGuarantees = slices.Clone(typ.FunctionEffectGuarantees)
		for _, parameter := range typ.FunctionParameterTypes {
			result.FunctionParameterTypes = append(result.FunctionParameterTypes, semanticSnapshotTypeSeen(parameter, seen))
		}
		if typ.FunctionReturnType != nil {
			value := semanticSnapshotTypeSeen(*typ.FunctionReturnType, seen)
			result.FunctionReturnType = &value
		}
	}
	result.TypeArgs = make([]Type, len(typ.TypeArgs))
	for index := range typ.TypeArgs {
		result.TypeArgs[index] = semanticSnapshotTypeSeen(typ.TypeArgs[index], seen)
	}
	result.Fields = make([]StructField, len(typ.Fields))
	for index, field := range typ.Fields {
		result.Fields[index] = field
		result.Fields[index].Type = semanticSnapshotTypeSeen(field.Type, seen)
		result.Fields[index].Tags = append([]StructTag(nil), field.Tags...)
	}
	// A register's bit layout is part of its post-Sema identity: receiver and
	// place facts must let Semantic IR build the same register definition as
	// a direct use of the type (MD-077 § 10(1)).
	result.RegisterAllocationOrder = typ.RegisterAllocationOrder
	result.RegisterByteOrder = typ.RegisterByteOrder
	result.RegisterShadow = typ.RegisterShadow
	// Field carriers keep their complete declared types (bit-backed enum
	// representation, nested register layout); the declaration is immutable.
	result.RegisterFields = append([]RegisterField(nil), typ.RegisterFields...)
	result.UnionVariants = make([]UnionVariant, len(typ.UnionVariants))
	for index, variant := range typ.UnionVariants {
		result.UnionVariants[index] = variant
		if variant.Payload != nil {
			payload := semanticSnapshotTypeSeen(*variant.Payload, seen)
			result.UnionVariants[index].Payload = &payload
		}
		result.UnionVariants[index].PayloadFields = make([]StructField, len(variant.PayloadFields))
		for fieldIndex, field := range variant.PayloadFields {
			result.UnionVariants[index].PayloadFields[fieldIndex] = field
			result.UnionVariants[index].PayloadFields[fieldIndex].Type = semanticSnapshotTypeSeen(field.Type, seen)
			result.UnionVariants[index].PayloadFields[fieldIndex].Tags = append([]StructTag(nil), field.Tags...)
		}
	}
	return result
}
