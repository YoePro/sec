package sema

import (
	"fmt"
	"math/big"
	"strings"

	"sec/internal/layout"
)

// LayoutRequirementOf maps a concrete Sema type to the plan-independent
// layout requirement the canonical resolver consumes (P24-10/16-21). The type
// identity is canonicalTypeIdentity, so nominal declarations and generic
// substitutions stay distinct and display names are never identity. The
// mapping selects no size or alignment; the resolver decides those under one
// CompilationPlan.
//
// Rules:
//   - rules/memory/layout.md — §§ 4, 11–13, 18, 19, 25, 39, 47.6
//   - rules/types/types.md — §§ 9.2–9.4, Named types
//   - rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 7–16
func LayoutRequirementOf(typ Type) layout.LayoutRequirement {
	return layoutMapper{}.of(typ, map[string]bool{})
}

// LayoutRequirementOf is the requirement of typ including the validated
// MD-019 struct modifiers this analyzer recorded, so the resolver places
// pack/minAlign/byteOffset structs exactly (layout.md § 47.3(4)).
// Rules: rules/memory/layout.md — §§ 27–29, 47.3(4); rules/declarations/struct.md — § 15A.
func (a *Analyzer) LayoutRequirementOf(typ Type) layout.LayoutRequirement {
	return layoutMapper{analyzer: a}.of(typ, map[string]bool{})
}

// layoutMapper maps Sema types to layout requirements; analyzer, when set,
// supplies the struct layout modifiers.
type layoutMapper struct {
	analyzer *Analyzer
}

// of maps one Sema type to its plan-independent layout requirement.
// Rules: rules/memory/layout.md — §§ 4, 11–16, 18–20, 25, 39, 47.
func (m layoutMapper) of(typ Type, visiting map[string]bool) layout.LayoutRequirement {
	if m.analyzer != nil && typ.BitWidth == 0 && !typ.Named && strings.HasPrefix(typ.Name, "c::") {
		// A detached snapshot drops the width the target's C ABI gives a
		// foreign scalar. The resolver keeps one answer per type identity,
		// so an incomplete request would also decide every later one.
		if scalar, known := m.analyzer.types[typ.Name]; known && scalar.Kind == typ.Kind {
			typ = scalar
		}
	}
	identity := canonicalTypeIdentity(typ)
	requirement := layout.LayoutRequirement{TypeIdentity: identity}
	if visiting[identity] {
		// A by-value revisit: hand the resolver the bare identity so its
		// in-progress stack reports the concrete cycle path.
		requirement.Kind = layout.LayoutStruct
		return requirement
	}
	visiting[identity] = true
	defer delete(visiting, identity)

	// owner.md §2(2): an indirection boundary, not an empty struct.
	if _, owner := ownerCarrierType(typ); owner {
		// The selected {address, domain} descriptor (layout.md § 25(7)).
		requirement.Kind, requirement.Descriptor = layout.LayoutDescriptor, "owner"
		return requirement
	}

	if isBuiltinArenaType(typ) {
		// The selected {base, cursor, capacity, allocator} value; its
		// ArenaDomain record lives in the backing (layout.md § 21(8)).
		requirement.Kind, requirement.Descriptor = layout.LayoutDescriptor, "arena"
		return requirement
	}
	if typ.Kind == StructType && ownsGrowableBacking(typ) {
		// A dynamic list has the descriptor of an owning array (layout.md § 21(7a)).
		requirement.Kind, requirement.Descriptor = layout.LayoutDescriptor, "dynamic-array"
		return requirement
	}
	if isAtomicType(typ) {
		// MD-095: Atomic[T] is atomic storage over T, never a fieldless
		// struct; the resolver applies the target's atomic minimum
		// (layout.md § 47.6).
		contained := m.of(typ.TypeArgs[0], visiting)
		requirement.Kind, requirement.Carrier = layout.LayoutAtomic, &contained
		return requirement
	}
	if typ.Named && typ.NamedBase != nil {
		carrier := m.of(*typ.NamedBase, visiting)
		requirement.Kind = layout.LayoutNamed
		requirement.Carrier = &carrier
		requirement.Validity = namedLayoutValidity(identity, typ)
		return requirement
	}
	switch typ.Kind {
	case BoolType:
		requirement.Kind, requirement.Scalar = layout.LayoutScalar, layout.ScalarBool
	case CharType:
		requirement.Kind, requirement.Scalar, requirement.WidthBits = layout.LayoutScalar, layout.ScalarChar, 8
	case RuneType:
		requirement.Kind, requirement.Scalar = layout.LayoutScalar, layout.ScalarRune
	case IntType, UintType:
		requirement.Kind = layout.LayoutScalar
		requirement.Scalar = layout.ScalarSigned
		if typ.Kind == UintType {
			requirement.Scalar = layout.ScalarUnsigned
		}
		switch {
		case typ.Name == "byte":
			requirement.Scalar, requirement.WidthBits = layout.ScalarByte, 8
		case typ.Name == "int" || typ.Name == "uint":
			requirement.TargetSized = true
		default:
			requirement.WidthBits = integerLayoutWidth(typ)
		}
	case FloatType:
		requirement.Kind, requirement.Scalar = layout.LayoutScalar, layout.ScalarFloat
		switch {
		case typ.Name == "float":
			requirement.TargetSized = true
		case wideFloatBits(typ.FloatBits):
			// C long double is stored in 16 bytes, also x87's 80 bits.
			requirement.WidthBits = 128
		case typ.FloatBits != 0:
			requirement.WidthBits = uint16(typ.FloatBits)
		case typ.Name == "float32":
			// Detached snapshot types omit FloatBits; the fixed-width
			// names carry their target-independent width (types.md).
			requirement.WidthBits = 32
		case typ.Name == "float64":
			requirement.WidthBits = 64
		}
	case DecimalType:
		requirement.Kind, requirement.Scalar, requirement.WidthBits = layout.LayoutScalar, layout.ScalarDecimal, 64
		if typ.Name == "decimal128" || typ.Underlying == "decimal128" {
			requirement.WidthBits = 128
		}
	case EnumType:
		requirement.Kind = layout.LayoutEnum
		carrier := builtinType(typ.Underlying)
		if !typ.AssociatedEnum && typ.BitWidth == 0 && carrier.Kind == StringType {
			// A string-backed enum lowers through the canonical string
			// representation with its closed declared values (enums.md § 19).
			underlying := m.of(carrier, visiting)
			requirement.Carrier = &underlying
			for _, name := range typ.EnumValues {
				member := layout.EnumMemberRequirement{Name: name}
				if text := typ.EnumConsts[name].StringValue; text != nil {
					value := *text
					member.Text = &value
				}
				requirement.EnumMembers = append(requirement.EnumMembers, member)
			}
			return requirement
		}
		if !typ.AssociatedEnum && typ.BitWidth > 0 && typ.BitWidth <= 65535 {
			// A bit-backed enum selects its own unsigned storage in the
			// resolver and is open over its complete bit domain
			// (layout.md § 14(3a); enums.md § 10).
			requirement.EnumBitWidth = uint16(typ.BitWidth)
		} else {
			// A named integer carrier (`type Code uint8; enum E: Code`) is
			// its base integer storage; nominal identity has no bits
			// (layout.md §§ 14(1), 18).
			carrierType := carrier
			if typ.EnumCarrier != nil && typ.EnumCarrier.Named {
				carrierType = *typ.EnumCarrier
			}
			base := carrierType
			for base.Named && base.NamedBase != nil {
				base = *base.NamedBase
			}
			if typ.AssociatedEnum || typ.BitWidth != 0 || (base.Kind != IntType && base.Kind != UintType) {
				return requirement
			}
			underlying := m.of(carrierType, visiting)
			requirement.Carrier = &underlying
			requirement.EnumOpen = enumIsOpen(typ)
		}
		for _, name := range typ.EnumValues {
			member := typ.EnumConsts[name]
			value := member.Value
			if value != nil {
				value = new(big.Int).Set(value)
			}
			requirement.EnumMembers = append(requirement.EnumMembers, layout.EnumMemberRequirement{Name: name, Value: value})
		}
	case RegisterType:
		// Exact bytes in the declared byte order (layout.md § 17(6)-(8)).
		requirement.Kind, requirement.RegisterByteOrder = layout.LayoutRegister, typ.RegisterByteOrder
		if typ.RegisterWidth > 0 && typ.RegisterWidth <= 65535 {
			requirement.RegisterBitWidth = uint16(typ.RegisterWidth)
		}
	case StructType:
		if typ.ForeignIncomplete {
			requirement.Kind = layout.LayoutOpaque
			return requirement
		}
		requirement.Kind, requirement.Overlapping = layout.LayoutStruct, typ.ForeignUnion
		var modifiers StructLayoutModifiers
		if m.analyzer != nil {
			modifiers, _ = m.analyzer.StructLayoutModifiersOf(typ)
		}
		requirement.Pack, requirement.MinAlign = copyBig(modifiers.Pack), copyBig(modifiers.MinAlign)
		for _, field := range typ.Fields {
			fieldModifiers := modifiers.Fields[field.Name]
			requirement.Fields = append(requirement.Fields, layout.FieldRequirement{Name: field.Name, Requirement: m.of(field.Type, visiting),
				MinAlign: copyBig(fieldModifiers.MinAlign), ByteOffset: copyBig(fieldModifiers.ByteOffset), Bitfield: bitfieldRequirement(field)})
		}
		for _, field := range typ.UnnamedBitfields {
			requirement.UnnamedBitfields = append(requirement.UnnamedBitfields, layout.UnnamedBitfieldRequirement{Before: field.Before, Width: field.Width, Requirement: m.of(field.Type, visiting)})
		}
	case ArrayType:
		count, fixed := exactFixedArrayLength(typ)
		if !fixed || typ.Element == nil {
			// An owning dynamic array is the selected {data, len, capacity,
			// allocator} descriptor over separate backing (layout.md § 21(7)).
			requirement.Kind = layout.LayoutDescriptor
			if arrayShapeOf(typ) == ArrayShapeDynamic && typ.Element != nil {
				requirement.Descriptor = "dynamic-array"
			}
			return requirement
		}
		element := m.of(*typ.Element, visiting)
		requirement.Kind, requirement.Element, requirement.Count = layout.LayoutArray, &element, count
	case UnitDimensionType:
		// The value {axes, byte_len, axis_count} (layout.md § 20(10)).
		requirement.Kind, requirement.Descriptor = layout.LayoutDescriptor, "unit-dimension"
	case ReferenceType, SliceType, StringType, StringViewType, RawPtrType, FunctionType, ForeignFunctionType:
		// Indirection: never a by-value containment edge (layout.md § 13(7)).
		requirement.Kind = layout.LayoutDescriptor
		switch typ.Kind {
		case StringType:
			// The selected {data, byte_len} descriptor (layout.md § 20(6)).
			requirement.Descriptor = "string"
		case StringViewType:
			// The selected {data, byte_len} descriptor (layout.md § 20(9)).
			requirement.Descriptor = "string-view"
		case SliceType:
			// The selected {data, len} descriptor (layout.md § 21(6)).
			requirement.Descriptor = "slice"
		case RawPtrType:
			// The default data address space (layout.md § 23(5)).
			requirement.Descriptor = "rawptr"
		case FunctionType:
			// {code, environment} (layout.md § 23A).
			requirement.Descriptor = "callable"
		case ForeignFunctionType:
			// One code address of the target (abi.md § 22).
			requirement.Descriptor = "c-function"
		case ReferenceType:
			if typ.Element != nil && typ.Element.Kind == SliceType {
				// ref T[] / ref mut T[] is the safe slice (layout.md § 21(6)).
				requirement.Descriptor = "slice"
				break
			}
			if typ.Element != nil && typ.Element.Kind == InterfaceType {
				// ref I / ref mut I also carries the dispatch table
				// (interfaces.md § 7.2(1)).
				requirement.Descriptor = "interface-view"
				break
			}
			// The proven/dynamic-epoch policy is a per-reference plan and
			// proof fact, not a type fact; unselected stays unsupported
			// (layout.md § 22(6)).
			requirement.Descriptor = "reference"
		}
	case UnionType:
		requirement.Kind = layout.LayoutVariant
		requirement.Variants = m.unionLayoutVariants(identity, typ, visiting)
	case ErrorRootType:
		if m.analyzer == nil {
			requirement.Kind = layout.LayoutKind(typ.Kind)
			break
		}
		requirement.Kind = layout.LayoutVariant
		requirement.Variants = m.unionLayoutVariants(identity, m.analyzer.OpenErrorType(), visiting)
	case ResultType:
		requirement.Kind = layout.LayoutVariant
		if len(typ.TypeArgs) != 2 {
			return requirement
		}
		for index, name := range []string{"Ok", "Err"} {
			variant := layout.VariantRequirement{Name: name}
			if arg := typ.TypeArgs[index]; arg.Kind != VoidType {
				payload := m.of(arg, visiting)
				variant.Payload = &payload
			}
			requirement.Variants = append(requirement.Variants, variant)
		}
	default:
		// The remaining families belong to later P24 stages; the resolver
		// reports them unsupported.
		requirement.Kind = layout.LayoutKind(typ.Kind)
	}
	return requirement
}

// unionLayoutVariants maps a concrete union, including Option[T], to its
// declaration-ordered variants (layout.md § 15(9)). Generic payloads are
// substituted from the instance arguments; a multi-field payload becomes one
// anonymous aggregate named after the variant.
// Rules: rules/memory/layout.md — §§ 15(2), 15(9), 16(5).
func (m layoutMapper) unionLayoutVariants(identity string, typ Type, visiting map[string]bool) []layout.VariantRequirement {
	var substitution map[string]Type
	if len(typ.GenericParameters) > 0 && len(typ.GenericParameters) == len(typ.TypeArgs) {
		substitution = map[string]Type{}
		for index, name := range typ.GenericParameters {
			substitution[name] = typ.TypeArgs[index]
		}
	}
	concrete := func(t Type) Type {
		if substitution == nil {
			return t
		}
		return substituteGenericType(t, substitution)
	}
	variants := make([]layout.VariantRequirement, 0, len(typ.UnionVariants))
	for _, declared := range typ.UnionVariants {
		variant := layout.VariantRequirement{Name: declared.Name}
		switch {
		case declared.Payload != nil:
			payload := m.of(concrete(*declared.Payload), visiting)
			variant.Payload = &payload
		case len(declared.PayloadFields) > 0:
			payload := layout.LayoutRequirement{TypeIdentity: identity + "." + declared.Name, Kind: layout.LayoutStruct}
			for _, field := range declared.PayloadFields {
				payload.Fields = append(payload.Fields, layout.FieldRequirement{Name: field.Name, Requirement: m.of(concrete(field.Type), visiting)})
			}
			variant.Payload = &payload
		}
		variants = append(variants, variant)
	}
	return variants
}

// integerLayoutWidth is the declared bit width of a fixed-width integer,
// derived from its exact range when no width is recorded.
func integerLayoutWidth(typ Type) uint16 {
	if typ.BitWidth > 0 {
		return uint16(typ.BitWidth)
	}
	if typ.MaxInteger == nil && !typ.Named {
		// A detached snapshot drops the integer domain; a fixed-width builtin
		// is recovered from its canonical declaration, never guessed.
		if builtin := builtinType(typ.Name); builtin.Kind == typ.Kind && (builtin.BitWidth > 0 || builtin.MaxInteger != nil) {
			typ = builtin
			if typ.BitWidth > 0 {
				return uint16(typ.BitWidth)
			}
		}
	}
	if typ.MaxInteger == nil {
		return 0
	}
	width := typ.MaxInteger.BitLen()
	if typ.Kind == IntType {
		width++
	}
	return uint16(width)
}

// namedLayoutValidity states the nominal and contract validity a named or
// constrained type adds over its carrier (layout.md § 31).
func namedLayoutValidity(identity string, typ Type) string {
	if len(typ.Contracts) == 0 {
		return ""
	}
	kinds := make([]string, 0, len(typ.Contracts))
	for _, contract := range typ.Contracts {
		kinds = append(kinds, strings.TrimPrefix(fmt.Sprintf("%T", contract), "sema."))
	}
	return identity + " contracts: " + strings.Join(kinds, ", ")
}

// copyBig detaches an optional modifier value from Sema state.
// Rules: rules/memory/layout.md — § 3 (detached requirements).
func copyBig(value *big.Int) *big.Int {
	if value == nil {
		return nil
	}
	return new(big.Int).Set(value)
}
