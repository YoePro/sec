package semantic

import (
	"fmt"
	"math/big"
	"slices"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// resolvedDefaultSupported selects canonical scalar defaults and the aggregate
// defaults supported by the requested package, retaining declared scalar widths.
// Rules: rules/types/default_values.md — Named types, Floating and decimal ranges;
// rules/mlir/packages/sec-mlir-dialect_package13.md — §26;
// rules/mlir/packages/sec-mlir-dialect_package14.md — §§24–27.
func (fb *functionBuilder) resolvedDefaultSupported(typ sema.Type) bool {
	switch typ.Kind {
	case sema.IntType, sema.UintType, sema.BoolType, sema.CharType, sema.RuneType,
		sema.StringType, sema.FloatType, sema.DecimalType:
		return true
	case sema.StructType:
		return fb.owner.maxPackage >= 13
	case sema.ArrayType:
		return fb.owner.maxPackage >= 14
	}
	return false
}

// buildResolvedDefault materializes exact canonical default facts without
// re-inferring an AST spelling or expanding compact fixed-array defaults.
// Rules: rules/types/default_values.md — Backend lowering, A.7–A.9;
// rules/mlir/packages/sec-mlir-dialect_package13.md — §26;
// rules/mlir/packages/sec-mlir-dialect_package14.md — §§24–27.
func (fb *functionBuilder) buildResolvedDefault(typ sema.Type, resolution sema.DefaultResolution, loc Location) (builtValue, error) {
	return fb.buildResolvedDefaultPlan(typ, resolution, loc, false)
}

// buildResolvedDefaultPlan retains the resolved default through recursive
// construction. A named array's carrier requests explicit compact templates
// for representation defaults too, so no implicit-default interpreter is needed
// by the native track. Zero extents construct no element.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21;
// rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 24–27;
// rules/types/default_values.md — §§ 20–23, 28.
func (fb *functionBuilder) buildResolvedDefaultPlan(typ sema.Type, resolution sema.DefaultResolution, loc Location, materializeArrays bool) (builtValue, error) {
	if typ.InvalidExplicitDefault || resolution.Kind == sema.NoDefault {
		return builtValue{}, fb.unsupported("invalid or unavailable resolved default for "+typ.Name, lexer.Token{File: loc.File, Line: loc.Line, Column: loc.Column})
	}
	if typ.Kind == sema.ArrayType && (typ.Named || typ.Declared) {
		return fb.buildNamedArrayDefault(typ, resolution, loc)
	}
	typeID, err := fb.owner.internType(typ)
	if err != nil {
		return builtValue{}, err
	}
	switch resolution.Kind {
	case sema.PrimitiveDefault, sema.NamedDefault, sema.RangeDefault, sema.MembershipDefault, sema.ExplicitTypeDefault:
		switch typ.Kind {
		case sema.BoolType:
			value := resolution.Value.Bool
			return fb.result(Operation{Kind: OpConstBool, Bool: &value, Location: loc}, typeID), nil
		case sema.EnumType:
			return fb.enumDefault(typ, resolution, typeID, loc)
		case sema.StringType:
			return fb.result(Operation{Kind: OpConstString, String: resolution.Value.String, Location: loc}, typeID), nil
		case sema.IntType, sema.UintType, sema.CharType, sema.RuneType:
			if resolution.Value.Integer == nil {
				return builtValue{}, fb.unsupported("non-integer scalar default", lexer.Token{})
			}
			return fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(resolution.Value.Integer), Location: loc}, typeID), nil
		case sema.FloatType:
			// The canonical carrier bits travel with the default so the
			// verifier can prove it against the type's contracts.
			return fb.buildFloatConstant(resolution.Value.Lexeme, typeID, loc)
		case sema.DecimalType:
			// MD-049 § 13(5): Sema's (coefficient, scale) pair, not the lexeme.
			decimal, parseErr := fb.decimalFromSemaConstant(resolution.Value, typeID)
			if parseErr != nil {
				return builtValue{}, parseErr
			}
			return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: loc}, typeID), nil
		}
	case sema.EnumDefault:
		// default_values.md § 32: the member marked default, otherwise the
		// first declared member, by identity rather than underlying value.
		return fb.enumDefault(typ, resolution, typeID, loc)
	case sema.StructDefault:
		definition, ok := fb.owner.structDefinition(typeID)
		if !ok {
			break
		}
		op := Operation{Kind: OpStructConstruct, Location: loc}
		resolvedByName := map[string]sema.DefaultResolution{}
		for _, field := range resolution.Fields {
			resolvedByName[field.Name] = field.Value
		}
		for index, field := range typ.Fields {
			value, valueErr := fb.buildResolvedDefaultPlan(field.Type, resolvedByName[field.Name], loc, materializeArrays)
			if valueErr != nil {
				return builtValue{}, valueErr
			}
			fb.markDefaultOrigin(value.id, DefaultContextAggregate, resolvedByName[field.Name].Kind)
			op.Operands = append(op.Operands, value.id)
			op.StructOrigins = append(op.StructOrigins, StructOriginDefault)
			op.StructActions = append(op.StructActions, StructActionConstructDirect)
			_ = definition.Fields[index]
		}
		return fb.result(op, typeID), nil
	case sema.UnionDefault:
		return fb.buildUnionDefault(typ, resolution, loc, func(child sema.Type, resolved sema.DefaultResolution, _ string) (builtValue, error) {
			return fb.buildResolvedDefaultPlan(child, resolved, loc, materializeArrays)
		})
	case sema.ArrayDefault:
		// SEC-MLIR Package 14 sections 24-27: array defaults remain one compact
		// semantic operation. Zero length never queries or constructs an element;
		// positive lengths use resolved infallible defaults. P14 retains its
		// trivial subset; P17 adds ownership and compact destruction (§65).
		length, fixed := sema.FixedArrayLength(typ)
		if typ.Kind != sema.ArrayType || typ.Element == nil || !fixed {
			return builtValue{}, fb.unsupported("dynamic or malformed array default", lexer.Token{})
		}
		if resolution.ArrayLengthDecimal != length.String() {
			return builtValue{}, fmt.Errorf("array default length fact mismatch for %s", typ.Name)
		}
		if length.Sign() != 0 && resolution.ArrayElementDefault == nil {
			return fb.buildExplicitArrayDefault(typ, resolution, typeID, loc, materializeArrays)
		}
		if length.Sign() != 0 {
			if resolution.ArrayElementDefault == nil || (!fb.owner.lowersOwnership() && (fb.owner.copyClassificationOf(*typ.Element) != sema.CopyTrivial || !fb.owner.triviallyDestructible(*typ.Element))) {
				return builtValue{}, fb.unsupported("non-trivial fixed-array default for "+typ.Name, lexer.Token{})
			}
		}
		elementType, elementErr := fb.owner.internType(*typ.Element)
		if elementErr != nil {
			return builtValue{}, elementErr
		}
		if length.Sign() != 0 && (materializeArrays || !representationDefault(fb.owner.module, elementType)) {
			// The element default is not implied by the element's
			// representation (a named type's range, membership or explicit
			// default, an enum's default member, or a struct reaching one):
			// array.default would leave it to a later stage that no longer
			// knows it. The resolved element default is built once and
			// copied into every element (P14 §§ 25–27).
			trivial := fb.owner.copyClassificationOf(*typ.Element) == sema.CopyTrivial && fb.owner.triviallyDestructible(*typ.Element)
			if !trivial && typeContainsArena(fb.owner.module, elementType) {
				// default_values.md § 65B(3): every Arena default constructs
				// its own fresh ArenaDomain, so one template cannot stand for
				// every element.
				return builtValue{}, fb.unsupported("fixed-array default of "+typ.Name+" whose element default contains an Arena (each Arena default needs its own domain)", lexer.Token{})
			}
			element, err := fb.buildResolvedDefaultPlan(*typ.Element, *resolution.ArrayElementDefault, loc, materializeArrays)
			if err != nil {
				return builtValue{}, err
			}
			fb.markDefaultOrigin(element.id, DefaultContextArrayElement, resolution.ArrayElementDefault.Kind)
			if trivial {
				return fb.result(Operation{Kind: OpArrayFill, Operands: []ValueID{element.id}, ArrayElementType: elementType, ArrayLength: length.String(), Location: loc}, typeID), nil
			}
			// A non-trivial element default is allocation- and resource-free
			// (default_values.md §§ 37, 49), so the one built template is
			// the value of every element's fresh default: array.default
			// consumes it and constructs each element from it in increasing
			// index order (P14 § 25; P17 § 65).
			value := fb.newValue(typeID, OwnershipOwned, loc)
			fb.emit(Operation{Kind: OpArrayDefault, Operands: []ValueID{element.id}, Results: []Value{value}, ArrayElementType: elementType, ArrayLength: length.String(), Location: loc})
			return builtValue{id: value.ID, typ: typeID}, nil
		}
		if materializeArrays && length.Sign() == 0 {
			return fb.result(Operation{Kind: OpArrayConstruct, ArrayElementType: elementType, ArrayLength: "0", Location: loc}, typeID), nil
		}
		op := Operation{
			Kind: OpArrayDefault, ArrayElementType: elementType,
			ArrayLength: length.String(), Location: loc,
		}
		if fb.owner.lowersOwnership() && (fb.owner.copyClassificationOf(typ) != sema.CopyTrivial || !fb.owner.triviallyDestructible(typ)) {
			value := fb.newValue(typeID, OwnershipOwned, loc)
			op.Results = []Value{value}
			fb.emit(op)
			return builtValue{id: value.ID, typ: typeID}, nil
		}
		return fb.result(op, typeID), nil
	}
	if _, dynamic := sema.ResolveDynamicArrayPlan(typ); fb.owner.lowersDynamicArrays() && (resolution.Kind == sema.EmptyDynamicArrayDefault || resolution.Kind == sema.CollectionDefault && dynamic) {
		// P18 § 7: the canonical empty owner; no element, no allocation.
		return fb.buildDynamicArrayEmpty(typeID, loc), nil
	}
	return builtValue{}, fb.unsupported("resolved default "+string(resolution.Kind)+" for "+typ.Name, lexer.Token{})
}

// buildUnionDefault constructs the variant marked `default` with the resolved
// default of its payload or payload fields, each built by child. step names the
// payload position below the union.
// Rules: rules/types/default_values.md — § 33;
// rules/mlir/packages/sec-mlir-dialect_package12.md — union construction.
func (fb *functionBuilder) buildUnionDefault(typ sema.Type, resolution sema.DefaultResolution, loc Location, child func(typ sema.Type, resolved sema.DefaultResolution, step string) (builtValue, error)) (builtValue, error) {
	typeID, err := fb.owner.internType(typ)
	if err != nil {
		return builtValue{}, err
	}
	definition, ok := fb.owner.unionDefinition(typeID)
	index := slices.IndexFunc(typ.UnionVariants, func(variant sema.UnionVariant) bool { return variant.Name == resolution.Variant })
	if !ok || index < 0 {
		return builtValue{}, fmt.Errorf("union default of %s has no selected variant", typ.Name)
	}
	variant := typ.UnionVariants[index]
	op := Operation{Kind: OpUnionConstruct, UnionVariant: UnionVariantIndex(index), Location: loc}
	add := func(typ sema.Type, resolved sema.DefaultResolution, step string) error {
		value, err := child(typ, resolved, step)
		if err != nil {
			return err
		}
		action := UnionPayloadConstructDirect
		if ownedCopyClass(fb.owner.module, value.typ) == "trivial" && trivialDestruction(fb.owner.module, value.typ) {
			action = UnionPayloadCopyTrivial
		}
		op.Operands, op.PayloadActions = append(op.Operands, value.id), append(op.PayloadActions, action)
		return nil
	}
	if resolution.Payload != nil && variant.Payload != nil {
		if err := add(*variant.Payload, *resolution.Payload, "payload"); err != nil {
			return builtValue{}, err
		}
	}
	for i, field := range resolution.Fields {
		if err := add(variant.PayloadFields[i].Type, field.Value, fmt.Sprintf("field%d", i)); err != nil {
			return builtValue{}, err
		}
		op.UnionFields = append(op.UnionFields, definition.Variants[index].PayloadFields[i].Name)
	}
	return fb.result(op, typeID), nil
}

// typeContainsArena reports an Arena reached through named types, struct
// fields or fixed-array elements, i.e. one a default constructs directly (an
// owning dynamic array's empty default constructs no element).
// Rules: rules/types/default_values.md — § 65B(3).
func typeContainsArena(module *Module, id TypeID) bool {
	return typeContainsArenaVisiting(module, id, map[TypeID]bool{})
}

// typeContainsArenaVisiting walks the type graph once per type for
// typeContainsArena.
// Rules: rules/types/default_values.md — § 65B(3).
func typeContainsArenaVisiting(module *Module, id TypeID, visiting map[TypeID]bool) bool {
	typ, ok := module.Types.Lookup(id)
	if !ok || visiting[id] {
		return false
	}
	visiting[id] = true
	defer delete(visiting, id)
	switch typ.Kind {
	case TypeArena:
		return true
	case TypeNamed:
		return typeContainsArenaVisiting(module, typ.Base, visiting)
	case TypeArray:
		return typeContainsArenaVisiting(module, typ.Element, visiting)
	case TypeResult:
		return typeContainsArenaVisiting(module, typ.Success, visiting) || typeContainsArenaVisiting(module, typ.Error, visiting)
	case TypeUnion:
		for _, definition := range module.Unions {
			if definition.TypeID != id {
				continue
			}
			for _, variant := range definition.Variants {
				if typeContainsArenaVisiting(module, variant.Payload, visiting) {
					return true
				}
				for _, field := range variant.PayloadFields {
					if typeContainsArenaVisiting(module, field.Type, visiting) {
						return true
					}
				}
			}
		}
	case TypeStruct:
		definition, ok := structDefinition(module, id)
		if !ok {
			return false
		}
		for _, field := range definition.Fields {
			if typeContainsArenaVisiting(module, field.Type, visiting) {
				return true
			}
		}
	}
	return false
}
