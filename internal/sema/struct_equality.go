package sema

import (
	"sec/internal/ast"
)

// ResolvedStructEquality is Sema's detached plan of a derived `==` or `!=`
// of one aggregate type. A struct lists its stored fields in declaration
// order, a union its variants with their payload, and a fixed array its one
// element comparison; each part compares with its own normal equality. A
// scalar part carries the resolved operator of that equality, a nested
// aggregate its own plan. Unavailable names a part whose equality has no
// runtime plan yet; the comparison is still valid source and stays a named
// lowering boundary.
//
// Rules:
//   - rules/declarations/struct.md — § 13
//   - rules/declarations/unions.md — § 14
//   - rules/collections/collections.md — § 10
//   - rules/foundations/operators.md — § 51(1)–(5)
type ResolvedStructEquality struct {
	Type        Type
	Fields      []ResolvedStructEqualityField
	Variants    []ResolvedUnionEqualityVariant
	Element     *ResolvedStructEqualityField
	Unavailable string
}

// ResolvedUnionEqualityVariant is one variant of a derived union equality:
// two values are equal only when both hold this variant and every part of
// its payload is equal. A single payload is one part without a name, a
// struct-like payload one part per field, and a bare variant has none.
// Rules: rules/declarations/unions.md — § 14.
type ResolvedUnionEqualityVariant struct {
	Index       int
	Name        string
	Parts       []ResolvedStructEqualityField
	NamedFields bool
}

// ResolvedStructEqualityField is one stored field of a derived struct
// equality: Index is its declaration-order position (the Semantic IR field
// identity). Exactly one of Leaf and Nested is set.
// Rules: rules/foundations/operators.md — § 51(5).
type ResolvedStructEqualityField struct {
	Index  int
	Name   string
	Type   Type
	Leaf   *ResolvedOperator
	Nested *ResolvedStructEquality
}

// structEqualityDepthLimit bounds nested plans; recursive by-value layouts
// are already rejected (S1055), so this only guards malformed input.
const structEqualityDepthLimit = 64

// recordStructEquality records the derived equality plan of an aggregate `==`
// or `!=` operator and returns its resolved operator kind.
// Rules: rules/declarations/struct.md — § 13; rules/declarations/unions.md — § 14;
// rules/collections/collections.md — § 10; rules/foundations/operators.md — § 51.
func (a *Analyzer) recordStructEquality(expr *ast.InfixExpression, left, right, result Type) (ResolvedOperatorKind, bool) {
	if !derivesEquality(left) || result.Kind != BoolType || !sameConcreteType(left, right) {
		return "", false
	}
	kinds := map[string]ResolvedOperatorKind{"==": ResolvedStructCompareEQ, "!=": ResolvedStructCompareNE}
	switch left.Kind {
	case UnionType:
		kinds = map[string]ResolvedOperatorKind{"==": ResolvedUnionCompareEQ, "!=": ResolvedUnionCompareNE}
	case ArrayType:
		kinds = map[string]ResolvedOperatorKind{"==": ResolvedArrayCompareEQ, "!=": ResolvedArrayCompareNE}
	}
	kind, ok := kinds[expr.Operator]
	if !ok {
		return "", false
	}
	if a.structEqualities == nil {
		a.structEqualities = map[*ast.InfixExpression]ResolvedStructEquality{}
	}
	a.structEqualities[expr] = a.structEqualityPlan(left, 0)
	return kind, true
}

// derivesEquality reports whether equality of typ is derived from its parts:
// a struct, a union or a fixed array. Duration compares as one count.
// Rules: rules/foundations/operators.md — § 51(5); rules/types/temporal.md — § 5.5.
func derivesEquality(typ Type) bool {
	switch typ.Kind {
	case StructType:
		return !isCoreDurationType(typ)
	case UnionType:
		return true
	case ArrayType:
		_, fixed := exactFixedArrayLength(typ)
		return fixed && typ.Element != nil
	}
	return false
}

// structEqualityPlan derives the part comparisons of one aggregate type. A
// part's equality is resolved exactly as `part == part` would be, so it
// compares with its own normal equality (operators.md § 51(5)).
// Rules: rules/foundations/operators.md — § 51(5); rules/declarations/unions.md — § 14.
func (a *Analyzer) structEqualityPlan(typ Type, depth int) ResolvedStructEquality {
	plan := ResolvedStructEquality{Type: typ}
	if depth > structEqualityDepthLimit {
		plan.Unavailable = "nested struct equality deeper than the supported limit"
		return plan
	}
	part := func(index int, name string, partType Type) ResolvedStructEqualityField {
		entry, unavailable := a.equalityPart(index, name, partType, depth)
		if plan.Unavailable == "" {
			plan.Unavailable = unavailable
		}
		return entry
	}
	for index, field := range typ.Fields {
		plan.Fields = append(plan.Fields, part(index, field.Name, field.Type))
	}
	for index, variant := range typ.UnionVariants {
		entry := ResolvedUnionEqualityVariant{Index: index, Name: variant.Name}
		if variant.Payload != nil {
			entry.Parts = append(entry.Parts, part(0, variant.Name, *variant.Payload))
		} else {
			entry.NamedFields = len(variant.PayloadFields) != 0
			for fieldIndex, field := range variant.PayloadFields {
				entry.Parts = append(entry.Parts, part(fieldIndex, field.Name, field.Type))
			}
		}
		plan.Variants = append(plan.Variants, entry)
	}
	if typ.Kind == ArrayType {
		element := part(0, "element", *typ.Element)
		plan.Element = &element
	}
	return plan
}

// equalityPart resolves how one part compares: a derived aggregate through its
// own plan, any other type through its ordinary operator. The second result
// names an equality without a runtime plan.
// Rules: rules/foundations/operators.md — § 51(5).
func (a *Analyzer) equalityPart(index int, name string, partType Type, depth int) (ResolvedStructEqualityField, string) {
	entry := ResolvedStructEqualityField{Index: index, Name: name, Type: partType}
	if derivesEquality(partType) {
		nested := a.structEqualityPlan(partType, depth+1)
		entry.Nested = &nested
		return entry, nested.Unavailable
	}
	if leaf, ok := a.fieldEqualityOperator(partType); ok {
		entry.Leaf = &leaf
		return entry, ""
	}
	return entry, "equality of field " + name + " of type " + typeDisplayName(partType)
}

// recordMembershipEquality records how a search compares its needle with an
// element of the searched array or slice: the element type's own equality.
// Rules: rules/foundations/operators.md — "Array and slice membership", § 51(5).
func (a *Analyzer) recordMembershipEquality(expr *ast.InfixExpression, collection Type) {
	if collection.Kind == ReferenceType && collection.Element != nil {
		collection = *collection.Element
	}
	if collection.Element == nil {
		return
	}
	part, unavailable := a.equalityPart(0, "element", *collection.Element, 0)
	if unavailable != "" {
		return
	}
	if a.membershipEqualities == nil {
		a.membershipEqualities = map[*ast.InfixExpression]ResolvedStructEqualityField{}
	}
	a.membershipEqualities[expr] = part
}

// ResolvedMembershipEqualityOf returns the element comparison of an `in` or
// `not in` search over an array or slice, when its equality has a plan.
// Rules: rules/foundations/operators.md — "Array and slice membership".
func (a *Analyzer) ResolvedMembershipEqualityOf(expr *ast.InfixExpression) (ResolvedStructEqualityField, bool) {
	if a == nil || expr == nil {
		return ResolvedStructEqualityField{}, false
	}
	part, ok := a.membershipEqualities[expr]
	return part, ok
}

// fieldEqualityOperator resolves the normal `==` of one field type.
// Rules: rules/foundations/operators.md — § 51(5).
func (a *Analyzer) fieldEqualityOperator(typ Type) (ResolvedOperator, bool) {
	return a.sameTypeComparison(typ, "==")
}

// sameTypeComparison resolves a comparison of two values of one type through
// the ordinary operator resolution, on a detached expression whose facts are
// removed again.
// Rules: rules/foundations/operators.md — § 51(5) and ordered comparison;
// rules/control-flow/flowcontrol_switch.md — §§ 6, 8, 10.
func (a *Analyzer) sameTypeComparison(typ Type, operator string) (ResolvedOperator, bool) {
	return a.sameTypeOperator(typ, operator, Type{Name: "bool", Kind: BoolType})
}

// sameTypeOperator resolves an operator over two values of one type with the
// given result, like sameTypeComparison.
// Rules: rules/foundations/operators.md — § 51(5);
// rules/control-flow/flowcontrol_for.md — § 28.
func (a *Analyzer) sameTypeOperator(typ Type, operator string, result Type) (ResolvedOperator, bool) {
	left, right := &ast.Identifier{}, &ast.Identifier{}
	expr := &ast.InfixExpression{Left: left, Operator: operator, Right: right}
	a.expressionTypes[left], a.expressionTypes[right] = typ, typ
	defer delete(a.expressionTypes, left)
	defer delete(a.expressionTypes, right)
	a.recordResolvedOperator(expr, result)
	resolved, ok := a.resolvedOperators[expr]
	delete(a.resolvedOperators, expr)
	if ok && resolved.Kind != ResolvedStructCompareEQ {
		return resolved, true
	}
	return ResolvedOperator{}, false
}

// ResolvedStructEqualityOf returns the derived equality plan of a struct
// `==` or `!=` operator.
// Rules: rules/declarations/struct.md — § 13.
func (a *Analyzer) ResolvedStructEqualityOf(expr *ast.InfixExpression) (ResolvedStructEquality, bool) {
	if a == nil || expr == nil {
		return ResolvedStructEquality{}, false
	}
	plan, ok := a.structEqualities[expr]
	return plan, ok
}
