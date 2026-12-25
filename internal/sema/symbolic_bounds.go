package sema

import (
	"math/big"
	"slices"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// symbolicBinding identifies the immutable integer binding a runtime index or
// range endpoint is written with. The zero value stands for the constant zero,
// so a constant is a bound without a binding.
type symbolicBinding struct {
	id          PlaceRootID
	declaration lexer.Token
	unsigned    bool
}

// symbolicBound is the exact value binding + offset. Integer arithmetic is
// checked, so an evaluated offset never wrapped (operators.md § 18).
type symbolicBound struct {
	binding symbolicBinding
	offset  *big.Int
}

// symbolicRelation is a fact about two bindings that held where the Place was
// formed: left + gap <= right, or left + gap != right when distinct is set.
// Both bindings are immutable, so the fact outlives the path that proved it.
type symbolicRelation struct {
	left, right PlaceRootID
	gap         *big.Int
	distinct    bool
}

// symbolicBounds describes one index or range as half-open symbolic endpoints;
// a missing endpoint is unknown. The value is never changed once attached to a
// projection, so copies of a Place may share it.
type symbolicBounds struct {
	start, end *symbolicBound
	bindings   []symbolicBinding
	relations  []symbolicRelation
}

// symbolicBoundOf reads an endpoint that is an integer constant, an immutable
// integer binding, or such a binding with a constant added or subtracted. A
// mutable, volatile or module-level value has no bound: it can differ between
// two evaluations.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 14.2(1), 14.3(4)
//   - rules/memory/memory_model.md — § 8(4)
//   - rules/foundations/operators.md — § 18(1)
func (a *Analyzer) symbolicBoundOf(expr ast.Expression) *symbolicBound {
	if expr == nil {
		return nil
	}
	if constant, ok := a.integerConstantValue(expr); ok {
		return &symbolicBound{offset: new(big.Int).Set(constant)}
	}
	switch expr := expr.(type) {
	case *ast.Identifier:
		symbol, exists := a.symbols.lookup(expr.Value)
		if !exists || symbol.Mutable && !a.currentStableBindings[expr.Value] || symbol.Volatile || symbol.ImplicitMember || !symbol.Local && !symbol.Parameter ||
			symbol.Storage == StorageOriginStatic || symbol.Storage == StorageOriginThreadLocal ||
			symbol.Type.Kind != IntType && symbol.Type.Kind != UintType {
			return nil
		}
		id := a.placeRootID(symbol.Token)
		if id == 0 {
			return nil
		}
		return &symbolicBound{binding: symbolicBinding{id: id, declaration: symbol.Token, unsigned: symbol.Type.Kind == UintType}, offset: new(big.Int)}
	case *ast.InfixExpression:
		if expr.Operator != "+" && expr.Operator != "-" {
			return nil
		}
		left, right := a.symbolicBoundOf(expr.Left), a.symbolicBoundOf(expr.Right)
		if left == nil || right == nil {
			return nil
		}
		if expr.Operator == "+" {
			if left.binding.id == 0 {
				left, right = right, left
			}
			if right.binding.id != 0 {
				return nil
			}
			return left.shifted(right.offset)
		}
		if right.binding.id != 0 {
			return nil
		}
		return left.shifted(new(big.Int).Neg(right.offset))
	}
	return nil
}

// shifted returns the bound moved by a constant.
// Rules: rules/memory/borrowing.md — § 14.3(4).
func (bound *symbolicBound) shifted(by *big.Int) *symbolicBound {
	return &symbolicBound{binding: bound.binding, offset: new(big.Int).Add(bound.offset, by)}
}

// symbolicIndexBounds is the one-element range of a runtime index.
// Rules: rules/memory/borrowing.md — § 14.2(1).
func (a *Analyzer) symbolicIndexBounds(index ast.Expression) *symbolicBounds {
	start := a.symbolicBoundOf(index)
	if start == nil {
		return nil
	}
	return a.newSymbolicBounds(start, start.shifted(big.NewInt(1)))
}

// symbolicSliceBounds normalizes a runtime range to half-open endpoints. An
// omitted end stays unknown.
// Rules: rules/memory/borrowing.md — § 14.3(1), § 14.3(4).
func (a *Analyzer) symbolicSliceBounds(expr *ast.SliceExpression) *symbolicBounds {
	start := &symbolicBound{offset: new(big.Int)}
	if expr.Start != nil {
		start = a.symbolicBoundOf(expr.Start)
	}
	end := a.symbolicBoundOf(expr.End)
	if end != nil && !expr.Exclusive {
		end = end.shifted(big.NewInt(1))
	}
	if start == nil && end == nil {
		return nil
	}
	return a.newSymbolicBounds(start, end)
}

// newSymbolicBounds attaches what is known about the bindings: an evaluated
// index or range is never negative and never reversed, and the comparisons
// proven on the path hold for good because the bindings cannot change.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 14.2(1), 14.3(4)
//   - rules/errors/panic.md — § 15.8(1)
func (a *Analyzer) newSymbolicBounds(start, end *symbolicBound) *symbolicBounds {
	bounds := &symbolicBounds{start: start, end: end}
	zero := &symbolicBound{offset: new(big.Int)}
	for _, bound := range []*symbolicBound{start, end} {
		if bound != nil && bound.binding.id != 0 {
			bounds.relate(zero, bound, 0, false)
			if bound.binding.unsigned {
				bounds.relate(zero, &symbolicBound{binding: bound.binding, offset: new(big.Int)}, 0, false)
			}
		}
	}
	if start != nil && end != nil {
		bounds.relate(start, end, 0, false)
	}
	for _, active := range a.activeConditionFacts {
		if active.fact.Condition != nil {
			a.collectSymbolicRelations(bounds, active.fact.Condition)
		}
	}
	return bounds
}

// collectSymbolicRelations keeps the comparisons of a proven condition that
// mention one of the bindings the bounds are written with.
// Rules: rules/errors/panic.md — § 15.6(1), § 15.8(1).
func (a *Analyzer) collectSymbolicRelations(bounds *symbolicBounds, condition ast.Expression) {
	infix, ok := condition.(*ast.InfixExpression)
	if !ok || infix == nil {
		return
	}
	if infix.Operator == "&&" {
		a.collectSymbolicRelations(bounds, infix.Left)
		a.collectSymbolicRelations(bounds, infix.Right)
		return
	}
	switch infix.Operator {
	case "<", "<=", ">", ">=", "==", "!=":
	default:
		return
	}
	left, right := a.symbolicBoundOf(infix.Left), a.symbolicBoundOf(infix.Right)
	if left == nil || right == nil || !bounds.mentions(left.binding.id) && !bounds.mentions(right.binding.id) {
		return
	}
	switch infix.Operator {
	case "<":
		bounds.relate(left, right, 1, false)
	case "<=":
		bounds.relate(left, right, 0, false)
	case ">":
		bounds.relate(right, left, 1, false)
	case ">=":
		bounds.relate(right, left, 0, false)
	case "==":
		bounds.relate(left, right, 0, false)
		bounds.relate(right, left, 0, false)
	case "!=":
		bounds.relate(left, right, 0, true)
	}
}

// mentions reports a binding that an endpoint is written with.
// Rules: rules/memory/borrowing.md — § 14.3(4).
func (bounds *symbolicBounds) mentions(id PlaceRootID) bool {
	return id != 0 && (bounds.start != nil && bounds.start.binding.id == id || bounds.end != nil && bounds.end.binding.id == id)
}

// relate records low + gap <= high, or low != high for a distinct relation, as
// a relation between the two bindings.
// Rules: rules/memory/borrowing.md — § 14.3(4).
func (bounds *symbolicBounds) relate(low, high *symbolicBound, gap int64, distinct bool) {
	if low.binding.id == high.binding.id {
		return
	}
	between := new(big.Int).Sub(low.offset, high.offset)
	between.Add(between, big.NewInt(gap))
	bounds.relations = append(bounds.relations, symbolicRelation{left: low.binding.id, right: high.binding.id, gap: between, distinct: distinct})
	for _, binding := range []symbolicBinding{low.binding, high.binding} {
		if binding.id != 0 && !slices.ContainsFunc(bounds.bindings, func(known symbolicBinding) bool { return known.id == binding.id }) {
			bounds.bindings = append(bounds.bindings, binding)
		}
	}
}

// symbolicProjectionBounds returns the endpoints of an index or range. A
// constant one is expressed as bounds without a binding.
// Rules: rules/memory/borrowing.md — §§ 14.1(1), 14.3(1).
func symbolicProjectionBounds(projection PlaceProjection) *symbolicBounds {
	if projection.symbolic != nil {
		return projection.symbolic
	}
	constant := func(value *big.Int) *symbolicBound {
		if value == nil {
			return nil
		}
		return &symbolicBound{offset: value}
	}
	switch projection.Kind {
	case PlaceIndex:
		if projection.DynamicIndex {
			return nil
		}
		start := constant(placeConstantIndexValue(projection.ConstantIndex))
		return &symbolicBounds{start: start, end: start.shifted(big.NewInt(1))}
	case PlaceSlice:
		return &symbolicBounds{start: constant(projection.SliceStart), end: constant(projection.SliceEnd)}
	}
	return nil
}

// projectionsAreSymbolicallyDisjoint proves that two indexes or ranges of the
// same storage share no element for every value of the bindings they are
// written with. No proof means a possible overlap.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 14.2(1), 14.3(4), 36(8)
//   - rules/memory/memory_model.md — § 8(4)
func projectionsAreSymbolicallyDisjoint(left, right PlaceProjection) bool {
	if left.symbolic == nil && right.symbolic == nil {
		return false
	}
	leftBounds, rightBounds := symbolicProjectionBounds(left), symbolicProjectionBounds(right)
	if leftBounds == nil || rightBounds == nil {
		return false
	}
	relations := slices.Concat(leftBounds.relations, rightBounds.relations)
	if symbolicallyOrdered(leftBounds.end, rightBounds.start, relations) ||
		symbolicallyOrdered(rightBounds.end, leftBounds.start, relations) {
		return true
	}
	return left.Kind == PlaceIndex && right.Kind == PlaceIndex &&
		symbolicallyDistinct(leftBounds.start, rightBounds.start, relations)
}

// symbolicallyOrdered proves low <= high from the offsets of one binding or
// from one relation between two bindings.
// Rules: rules/memory/borrowing.md — § 14.3(4).
func symbolicallyOrdered(low, high *symbolicBound, relations []symbolicRelation) bool {
	if low == nil || high == nil {
		return false
	}
	need := new(big.Int).Sub(low.offset, high.offset)
	if low.binding.id == high.binding.id {
		return need.Sign() <= 0
	}
	return slices.ContainsFunc(relations, func(relation symbolicRelation) bool {
		return !relation.distinct && relation.left == low.binding.id && relation.right == high.binding.id && need.Cmp(relation.gap) <= 0
	})
}

// symbolicallyDistinct proves that two indexes differ from a `!=` fact.
// Rules: rules/memory/borrowing.md — § 14.2(1).
func symbolicallyDistinct(left, right *symbolicBound, relations []symbolicRelation) bool {
	if left == nil || right == nil {
		return false
	}
	difference := new(big.Int).Sub(left.offset, right.offset)
	return slices.ContainsFunc(relations, func(relation symbolicRelation) bool {
		if !relation.distinct {
			return false
		}
		return relation.left == left.binding.id && relation.right == right.binding.id && relation.gap.Cmp(difference) == 0 ||
			relation.left == right.binding.id && relation.right == left.binding.id && new(big.Int).Neg(relation.gap).Cmp(difference) == 0
	})
}

// sameSymbolicBounds reports the same endpoints with the same known relations.
// Rules: rules/memory/borrowing.md — § 14.3(4).
func sameSymbolicBounds(left, right *symbolicBounds) bool {
	if left == right {
		return true
	}
	if left == nil || right == nil {
		return false
	}
	same := func(left, right *symbolicBound) bool {
		if left == nil || right == nil {
			return left == right
		}
		return left.binding.id == right.binding.id && left.offset.Cmp(right.offset) == 0
	}
	return same(left.start, right.start) && same(left.end, right.end) &&
		slices.EqualFunc(left.relations, right.relations, func(left, right symbolicRelation) bool {
			return left.left == right.left && left.right == right.right && left.distinct == right.distinct && left.gap.Cmp(right.gap) == 0
		})
}

// joinSymbolicPlaces lets one Place stand for two that differ at most in their
// symbolic bounds: a bound only one of them has proves nothing for both.
// Rules: rules/memory/borrowing.md — §§ 12(8), 14.3(4).
func joinSymbolicPlaces(kept *Place, other Place) {
	for index := range kept.Projections {
		if index < len(other.Projections) && !sameSymbolicBounds(kept.Projections[index].symbolic, other.Projections[index].symbolic) {
			kept.Projections[index].symbolic = nil
		}
	}
}

// withoutSymbolicBounds returns the Place without the symbolic bounds that
// forget selects; a nil forget drops all of them.
// Rules: rules/memory/borrowing.md — § 14.3(4).
func withoutSymbolicBounds(place Place, forget func(symbolicBinding) bool) Place {
	place = clonePlace(place)
	drop := func(projections []PlaceProjection) {
		for index := range projections {
			bounds := projections[index].symbolic
			if bounds != nil {
				projections[index].symbolic = bounds.without(forget)
			}
		}
	}
	drop(place.Projections)
	for index := range place.AlternativeOrigins {
		drop(place.AlternativeOrigins[index].Projections)
	}
	return place
}

// without returns the bounds with every endpoint and relation removed that is
// written with a binding forget selects, or nil when no endpoint remains.
// Rules: rules/memory/borrowing.md — § 14.3(4).
func (bounds *symbolicBounds) without(forget func(symbolicBinding) bool) *symbolicBounds {
	if forget == nil {
		return nil
	}
	if !slices.ContainsFunc(bounds.bindings, forget) {
		return bounds
	}
	keep := func(bound *symbolicBound) *symbolicBound {
		if bound != nil && bound.binding.id != 0 && forget(bound.binding) {
			return nil
		}
		return bound
	}
	left := &symbolicBounds{start: keep(bounds.start), end: keep(bounds.end)}
	if left.start == nil && left.end == nil {
		return nil
	}
	forgotten := map[PlaceRootID]bool{}
	for _, binding := range bounds.bindings {
		if forget(binding) {
			forgotten[binding.id] = true
		} else {
			left.bindings = append(left.bindings, binding)
		}
	}
	for _, relation := range bounds.relations {
		if !forgotten[relation.left] && !forgotten[relation.right] {
			left.relations = append(left.relations, relation)
		}
	}
	return left
}

// forgetIterationBounds drops the symbolic bounds a borrow carries into the
// next iteration of the current loop when they are written with a binding the
// loop declares: that binding has another value in every iteration.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 14.3(4), 18
//   - rules/control-flow/flowcontrol_for.md — §§ 30–31
func (a *Analyzer) forgetIterationBounds(borrows map[string][]borrowRecord, origins map[string]localReferenceOrigin) {
	forget := func(symbolicBinding) bool { return true }
	if count := len(a.loopStarts); count > 0 {
		start := a.loopStarts[count-1]
		forget = func(binding symbolicBinding) bool {
			return binding.declaration.File != start.File || !tokenBefore(binding.declaration, start)
		}
	}
	for _, records := range borrows {
		for index := range records {
			records[index].Place = withoutSymbolicBounds(records[index].Place, forget)
		}
	}
	for name, origin := range origins {
		origins[name] = withoutSymbolicOriginBounds(origin, forget)
	}
}

// withoutSymbolicOriginBounds applies withoutSymbolicBounds to every Place of a
// reference origin and of the references it contains.
// Rules: rules/memory/borrowing.md — § 14.3(4).
func withoutSymbolicOriginBounds(origin localReferenceOrigin, forget func(symbolicBinding) bool) localReferenceOrigin {
	origin.Place = withoutSymbolicBounds(origin.Place, forget)
	for index := range origin.Places {
		origin.Places[index] = withoutSymbolicBounds(origin.Places[index], forget)
	}
	for path, child := range origin.Contained {
		origin.Contained[path] = withoutSymbolicOriginBounds(child, forget)
	}
	return origin
}
