package sema

import (
	"sec/internal/ast"
)

// ResolvedStructEquality is Sema's detached plan of a derived struct `==` or
// `!=`: the stored fields of the one nominal struct type in declaration
// order, each compared with its own normal equality. A scalar field carries
// the resolved operator of that equality, a nested struct field its own
// plan. Unavailable names a field whose equality has no runtime plan yet;
// the comparison is still valid source and stays a named lowering boundary.
//
// Rules:
//   - rules/declarations/struct.md — § 13
//   - rules/foundations/operators.md — § 51(1)–(5)
type ResolvedStructEquality struct {
	Type        Type
	Fields      []ResolvedStructEqualityField
	Unavailable string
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

// recordStructEquality records the derived equality plan of a struct `==` or
// `!=` operator and returns its resolved operator kind.
// Rules: rules/declarations/struct.md — § 13; rules/foundations/operators.md — § 51.
func (a *Analyzer) recordStructEquality(expr *ast.InfixExpression, left, right, result Type) (ResolvedOperatorKind, bool) {
	if left.Kind != StructType || right.Kind != StructType || result.Kind != BoolType || !sameConcreteType(left, right) {
		return "", false
	}
	kind, ok := map[string]ResolvedOperatorKind{"==": ResolvedStructCompareEQ, "!=": ResolvedStructCompareNE}[expr.Operator]
	if !ok {
		return "", false
	}
	if a.structEqualities == nil {
		a.structEqualities = map[*ast.InfixExpression]ResolvedStructEquality{}
	}
	a.structEqualities[expr] = a.structEqualityPlan(left, 0)
	return kind, true
}

// structEqualityPlan derives the field comparisons of one struct type. A
// field's equality is resolved exactly as `field == field` would be, so a
// field compares with its own normal equality (operators.md § 51(5)).
// Rules: rules/foundations/operators.md — § 51(5).
func (a *Analyzer) structEqualityPlan(typ Type, depth int) ResolvedStructEquality {
	plan := ResolvedStructEquality{Type: typ}
	if depth > structEqualityDepthLimit {
		plan.Unavailable = "nested struct equality deeper than the supported limit"
		return plan
	}
	for index, field := range typ.Fields {
		entry := ResolvedStructEqualityField{Index: index, Name: field.Name, Type: field.Type}
		if field.Type.Kind == StructType && !isCoreDurationType(field.Type) {
			nested := a.structEqualityPlan(field.Type, depth+1)
			if nested.Unavailable != "" && plan.Unavailable == "" {
				plan.Unavailable = nested.Unavailable
			}
			entry.Nested = &nested
		} else if leaf, ok := a.fieldEqualityOperator(field.Type); ok {
			entry.Leaf = &leaf
		} else if plan.Unavailable == "" {
			plan.Unavailable = "equality of field " + field.Name + " of type " + typeDisplayName(field.Type)
		}
		plan.Fields = append(plan.Fields, entry)
	}
	return plan
}

// fieldEqualityOperator resolves the normal `==` of one field type through
// the ordinary operator resolution, on a detached expression whose facts are
// removed again.
// Rules: rules/foundations/operators.md — § 51(5).
func (a *Analyzer) fieldEqualityOperator(typ Type) (ResolvedOperator, bool) {
	left, right := &ast.Identifier{}, &ast.Identifier{}
	expr := &ast.InfixExpression{Left: left, Operator: "==", Right: right}
	a.expressionTypes[left], a.expressionTypes[right] = typ, typ
	defer delete(a.expressionTypes, left)
	defer delete(a.expressionTypes, right)
	a.recordResolvedOperator(expr, Type{Name: "bool", Kind: BoolType})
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
