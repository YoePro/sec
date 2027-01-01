package sema

import (
	"math/big"
	"slices"

	"sec/internal/ast"
)

// explicitDefaultResolution returns the resolution of a declared default. An
// aggregate value becomes the same resolution tree an implicit default has, so
// consumers construct it the ordinary way; a scalar or pending value stays one
// explicit constant.
// Rules: rules/types/default_values.md — §§ 7, 18, 28–29, 31–33.
func explicitDefaultResolution(typ Type, value DefaultConstant) DefaultResolution {
	explicit := DefaultResolution{Kind: ExplicitTypeDefault, Value: value}
	aggregate := value.Aggregate
	if aggregate == nil {
		return explicit
	}
	switch {
	case isDefaultableEmptyListType(typ):
		return DefaultResolution{Kind: CollectionDefault}
	case isDefaultableEmptySetType(typ):
		return DefaultResolution{Kind: EmptySetDefault}
	case typ.Kind == ArrayType && typ.Element != nil:
		if arrayShapeOf(typ) == ArrayShapeDynamic {
			return DefaultResolution{Kind: EmptyDynamicArrayDefault}
		}
		result := DefaultResolution{Kind: ArrayDefault, ArrayLengthDecimal: big.NewInt(int64(len(aggregate.Elements))).String()}
		for _, element := range aggregate.Elements {
			result.Elements = append(result.Elements, explicitDefaultResolution(*typ.Element, element))
		}
		return result
	case aggregate.Variant != "":
		payload, fields, ok := cteMaterializedVariant(typ, aggregate.Variant)
		if !ok {
			return DefaultResolution{Kind: NoDefault}
		}
		result := DefaultResolution{Kind: UnionDefault, Variant: aggregate.Variant}
		switch {
		case aggregate.Payload == nil:
		case len(fields) != 0:
			result.Fields = explicitFieldDefaults(fields, *aggregate.Payload)
		case payload != nil:
			resolved := explicitDefaultResolution(*payload, *aggregate.Payload)
			result.Payload = &resolved
		}
		return result
	case typ.Kind == StructType:
		return DefaultResolution{Kind: StructDefault, Fields: explicitFieldDefaults(typ.Fields, value)}
	}
	return explicit
}

// explicitFieldDefaults resolves the fields of an aggregate value in
// declaration order.
// Rules: rules/types/default_values.md — §§ 7, 18, 33.
func explicitFieldDefaults(fields []StructField, value DefaultConstant) []DefaultField {
	result := make([]DefaultField, 0, len(fields))
	for _, field := range fields {
		result = append(result, DefaultField{Name: field.Name, Value: explicitDefaultResolution(field.Type, value.Aggregate.Fields[field.Name])})
	}
	return result
}

// aggregateDefaultRepresentable reports whether an aggregate constant is a
// value of typ: its nominal type, exact length and variant match and every
// contained value is representable by, and valid for, its own type. The
// contracts of typ itself are left to firstViolatedContract.
// Rules: rules/types/default_values.md — §§ 7(4), 16, 49;
// rules/types/contracts.md — § 11(2).
func aggregateDefaultRepresentable(typ Type, value DefaultConstant) bool {
	aggregate := value.Aggregate
	contained := func(typ Type, value DefaultConstant) bool {
		return defaultRepresentable(typ, value) && defaultConstantSatisfies(typ, value)
	}
	fields := func(declared []StructField, value DefaultConstant) bool {
		if value.Aggregate == nil || len(value.Aggregate.Fields) != len(declared) {
			return false
		}
		for _, field := range declared {
			child, found := value.Aggregate.Fields[field.Name]
			if !found || !contained(field.Type, child) {
				return false
			}
		}
		return true
	}
	if typ.Kind == ArrayType {
		if typ.Element == nil || value.Kind != ArrayType {
			return false
		}
		if arrayShapeOf(typ) == ArrayShapeDynamic {
			// Only the empty owner needs no allocation.
			return len(aggregate.Elements) == 0
		}
		length, fixed := FixedArrayLength(typ)
		if !fixed || length.Cmp(big.NewInt(int64(len(aggregate.Elements)))) != 0 {
			return false
		}
		for _, element := range aggregate.Elements {
			if !contained(*typ.Element, element) {
				return false
			}
		}
		return true
	}
	if isDefaultableEmptyListType(typ) || isDefaultableEmptySetType(typ) {
		return value.Kind == ArrayType && len(aggregate.Elements) == 0
	}
	if !sameAggregateCarrier(typ, aggregate.Type) {
		return false
	}
	if typ.Kind == StructType {
		return aggregate.Variant == "" && fields(typ.Fields, value)
	}
	payload, declared, ok := cteMaterializedVariant(typ, aggregate.Variant)
	switch {
	case !ok:
		return false
	case len(declared) != 0:
		return aggregate.Payload != nil && fields(declared, *aggregate.Payload)
	case payload == nil || payload.Kind == VoidType:
		return true
	}
	return aggregate.Payload != nil && contained(*payload, *aggregate.Payload)
}

// sameAggregateCarrier reports whether value is typ or a type typ names.
// Rules: rules/types/types.md — § 25.
func sameAggregateCarrier(typ, value Type) bool {
	identity := canonicalTypeIdentity(value)
	for current := &typ; current != nil; current = current.NamedBase {
		if canonicalTypeIdentity(*current) == identity {
			return true
		}
	}
	return false
}

// aggregateDefaultSatisfies checks the length and uniqueness contracts of an
// array constant; other aggregates accept no contract.
// Rules: rules/types/contracts.md — §§ 9, 10, 11(2).
func aggregateDefaultSatisfies(typ Type, value DefaultConstant) bool {
	elements := value.Aggregate.Elements
	length := big.NewInt(int64(len(elements)))
	for _, contract := range typ.Contracts {
		if membership, ok := contract.(MembershipContract); ok && aggregateMembershipType(typ) {
			if !slices.ContainsFunc(membership.Values, func(member DefaultConstant) bool { return defaultConstantsEqual(member, value) }) {
				return false
			}
			continue
		}
		if typ.Kind != ArrayType && !isDefaultableEmptyListType(typ) && !isDefaultableEmptySetType(typ) {
			return false
		}
		if marker, ok := contract.(MarkerContract); ok && marker.Name == "unique" {
			for left := range elements {
				for right := left + 1; right < len(elements); right++ {
					if defaultConstantsEqual(elements[left], elements[right]) {
						return false
					}
				}
			}
			continue
		}
		single := typ
		single.Contracts = []Contract{contract}
		if !collectionDefaultSatisfiesContracts(single, length) {
			return false
		}
	}
	return true
}

// aggregateConstantsEqual compares two aggregate constants by structure.
// Rules: rules/types/contracts.md — §§ 9, 10 (equality of the element type).
func aggregateConstantsEqual(left, right *CompileTimeAggregate) bool {
	if left == nil || right == nil {
		return left == right
	}
	if left.Variant != right.Variant || (left.Payload == nil) != (right.Payload == nil) ||
		len(left.Elements) != len(right.Elements) || len(left.Fields) != len(right.Fields) {
		return false
	}
	if left.Payload != nil && !defaultConstantsEqual(*left.Payload, *right.Payload) {
		return false
	}
	for index := range left.Elements {
		if !defaultConstantsEqual(left.Elements[index], right.Elements[index]) {
			return false
		}
	}
	for name, value := range left.Fields {
		other, found := right.Fields[name]
		if !found || !defaultConstantsEqual(value, other) {
			return false
		}
	}
	return true
}

// emptyCollectionDefault recognizes the empty literal of an owning dynamic
// array, list or set: the only value of these types that needs no allocation.
// It has no elements, whatever the element type.
// Rules: rules/types/default_values.md — §§ 7(4), 29, 31, 31A, 49;
// rules/collections/collections.md — §§ 6.2, 13.3.
func emptyCollectionDefault(expr ast.Expression, typ Type) (DefaultConstant, bool) {
	empty := DefaultConstant{Kind: ArrayType, Lexeme: "[]", Aggregate: &CompileTimeAggregate{Type: typ}}
	switch literal := expr.(type) {
	case *ast.ArrayLiteral:
		return empty, len(literal.Elements) == 0 && typ.Kind == ArrayType && arrayShapeOf(typ) == ArrayShapeDynamic
	case *ast.SetLiteral:
		return empty, !literal.Invalid && len(literal.Elements) == 0 && (isDefaultableEmptySetType(typ) || isDefaultableEmptyListType(typ))
	case *ast.CollectionLiteral:
		return empty, isDefaultableEmptyListType(typ)
	}
	return DefaultConstant{}, false
}
