package sema

import (
	"math/big"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// CollectionDefault is the allocation-free empty default of a compiler-known
// list: length zero, no live elements, and no allocation.
//
// Rule: rules/types/default_values.md — "List defaults".
const CollectionDefault DefaultKind = "collection"

// isDefaultableEmptyListType recognizes canonical lists and named derivations
// whose empty default exists independently of element defaultability.
//
// Rules:
//   - rules/types/default_values.md — "Named types", "List defaults"
//   - rules/collections/collections.md — §13.3 empty list state
func isDefaultableEmptyListType(typ Type) bool {
	return (isCompilerKnownListType(typ) || typ.Kind == StructType && typ.EmptyListDefault && len(typ.TypeArgs) == 1) && len(typ.ConstArgs) <= 1
}

// inferCollectionLiteral types the empty list literals `list[T] {}` and
// `list[T, Capacity] {}` as collection literals rather than struct
// construction. A literal synthesized for an omitted default carries no source
// type and adopts the expected list type of its storage site.
//
// Rules:
//   - rules/collections/collections.md — §13.3 canonical explicit empty forms
//   - rules/types/default_values.md — "List defaults"
func (a *Analyzer) inferCollectionLiteral(expr *ast.CollectionLiteral) (Type, expressionValue) {
	display := expressionValue{Display: expr.String()}
	if expr.Invalid {
		return Type{Kind: InvalidType}, display
	}
	if expr.Type == nil {
		expected, ok := a.expectedExpressionTypes[expr]
		if !ok || !isDefaultableEmptyListType(expected) {
			return Type{Kind: InvalidType}, display
		}
		return expected, expressionValue{Display: typeDisplayName(expected) + " {}"}
	}
	typ, ok := a.resolveType(expr.Type)
	if !ok || typ.Kind == InvalidType {
		return Type{Kind: InvalidType}, display
	}
	if !isDefaultableEmptyListType(typ) {
		a.addErrorAtToken(expr.Token, "%s {} is not a collection literal; only list[T] {} and list[T, Capacity] {} are defined", typeDisplayName(typ))
		return Type{Kind: InvalidType}, display
	}
	return typ, expressionValue{Display: typeDisplayName(typ) + " {}"}
}

// inferSetLiteral types a set literal. An explicit set[T] or set[T, N]
// selects the identity; otherwise an expected set type from an ordinary
// contextual position applies; otherwise a nonempty literal whose elements
// all have the same complete type T infers dynamic set[T]. An empty literal
// without context, heterogeneous elements and elements incompatible with the
// target element type are mandatory errors. Each element is evaluated once in
// source order through the shared literal element path, so move-only sources
// need the explicit transfer marker. Typed empty literals are allocation-free
// values; a nonempty literal publishes its construction plan, whose effects
// and protection are reported by reportSetLiteralConstructions.
//
// Rules:
//   - rules/foundations/grammar.md — §72A
//   - rules/types/types.md — §17.5(MD-137)
//   - rules/types/default_values.md — §31A
//   - rules/collections/collections.md — §15.1A(1)–(3)
func (a *Analyzer) inferSetLiteral(expr *ast.SetLiteral) (Type, expressionValue) {
	display := expressionValue{Display: expr.String()}
	if expr.Invalid {
		return Type{Kind: InvalidType}, display
	}
	target, known := a.setLiteralTarget(expr)
	if expr.Type != nil && !known {
		return Type{Kind: InvalidType}, display
	}
	if !known && len(expr.Elements) == 0 {
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.SetLiteralElementTypeUnknown,
			"Write the element type explicitly, as in `set[int] {}`, or give the binding a set type: `let values: set[int] := {}`.",
			"cannot infer the element type of an empty set literal")
		return Type{Kind: InvalidType}, display
	}
	elementTarget := Type{Kind: InvalidType}
	if known {
		elementTarget = target.TypeArgs[0]
	}
	var inferred Type
	actions := make([]ResolvedArrayTransferAction, 0, len(expr.Elements))
	for index, element := range expr.Elements {
		elementType, action := a.resolveOrdinaryArrayElement(element, elementTarget)
		actions = append(actions, action)
		if elementType.Kind == InvalidType {
			return Type{Kind: InvalidType}, display
		}
		want := elementTarget
		if !known {
			if index == 0 {
				inferred = elementType
				continue
			}
			want = inferred
		}
		compatible := sameConcreteType(want, elementType)
		if known {
			if a.rejectImplicitBorrow(want, elementType, element) {
				return Type{Kind: InvalidType}, display
			}
			compatible = a.canInitialize(want, elementType, element)
		}
		if !compatible {
			before := len(a.errors)
			a.addTypeMismatchError(expressionToken(element), want, elementType, element,
				"set literal element has type %s; expected %s", typeDisplayName(elementType), typeDisplayName(want))
			// A more specific mentor diagnostic keeps its own identity.
			if len(a.errors) > before && a.errors[len(a.errors)-1].ID == "" {
				a.errors[len(a.errors)-1].ID = diagnostics.SetLiteralElementTypeMismatch
				if a.errors[len(a.errors)-1].Help == "" {
					a.errors[len(a.errors)-1].Help = "Every element of a set literal has the set's element type; convert the element explicitly or write the intended set type, as in `set[" + typeDisplayName(want) + "] { ... }`."
				}
			}
			return Type{Kind: InvalidType}, display
		}
		if known && a.checkDeclaredContractExpression(want, element) {
			return Type{Kind: InvalidType}, display
		}
	}
	if !known {
		target = a.intrinsicGenericType("set", inferred)
		if !a.validateCompilerKnownGenericType(expr.Token, &target) {
			return Type{Kind: InvalidType}, display
		}
	}
	if len(expr.Elements) == 0 {
		return target, expressionValue{Display: typeDisplayName(target) + " {}"}
	}
	a.recordSetLiteralConstruction(expr, target, actions)
	return target, display
}

// ResolvedSetLiteralPlan is the Sema construction plan of a nonempty set
// literal: the constructed identity, its element type, one transfer action
// per source element in evaluation order, the bounded capacity when the
// identity is bounded, the active allocation context and whether try
// protects the construction. Elements contribute with Add membership:
// duplicates form one member and a non-retained duplicate is cleaned up
// exactly once; distinct members count against a bounded capacity; failure
// destroys inserted members and returns no partial set without undoing
// completed element effects. Consumers must not rediscover these facts from
// syntax.
//
// Rules:
//   - rules/collections/collections.md — §15.1A(2)–(7)
type ResolvedSetLiteralPlan struct {
	Type        Type
	ElementType Type
	Elements    []ResolvedArrayTransferAction
	// Capacity is the bounded maximum of set[T, N]; nil for a dynamic set.
	Capacity    *big.Int
	Allocation  AllocationContext
	Protected   bool
	FailureType Type
}

// setLiteralSite is one nonempty set construction for effect publication.
type setLiteralSite struct {
	callable  CallableID
	reachable bool
	token     lexer.Token
}

// recordSetLiteralConstruction publishes the construction plan and site of a
// nonempty set literal; effects are published once protection is known.
// Rules: rules/collections/collections.md — §15.1A(2)–(7).
func (a *Analyzer) recordSetLiteralConstruction(expr *ast.SetLiteral, target Type, actions []ResolvedArrayTransferAction) {
	carrier := target
	seen := map[*Type]bool{}
	for carrier.NamedBase != nil && !seen[carrier.NamedBase] {
		seen[carrier.NamedBase] = true
		carrier = *carrier.NamedBase
	}
	plan := ResolvedSetLiteralPlan{Type: target, ElementType: carrier.TypeArgs[0], Elements: actions,
		Allocation: a.activeAllocationContext(), FailureType: a.types["CollectionError"]}
	if len(carrier.ConstArgs) == 1 {
		plan.Capacity = big.NewInt(int64(carrier.ConstArgs[0]))
	}
	a.resolvedSetLiterals[expr] = plan
	a.setLiteralSites[expr] = setLiteralSite{callable: a.currentCallable, reachable: a.callGraphPathReachable && !a.summaryPass, token: expr.Token}
}

// ResolvedSetLiteralPlanOf reads the construction plan of a nonempty set
// literal, detached. Rules: rules/collections/collections.md — §15.1A.
func (a *Analyzer) ResolvedSetLiteralPlanOf(expr *ast.SetLiteral) (ResolvedSetLiteralPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedSetLiteralPlan{}, false
	}
	plan, ok := a.resolvedSetLiterals[expr]
	if !ok {
		return ResolvedSetLiteralPlan{}, false
	}
	plan.Elements = append([]ResolvedArrayTransferAction(nil), plan.Elements...)
	if plan.Capacity != nil {
		plan.Capacity = new(big.Int).Set(plan.Capacity)
	}
	plan.Protected = a.protectedSetLiterals[expr]
	return plan, true
}

// reportSetLiteralConstructions publishes every nonempty set construction's
// effects after try protection is known: construction may allocate (try does
// not remove allocation for @noAlloc), needs an allocation context, and,
// without try, may panic with CollectionConstructionFailure. A protected
// construction instead fails through CollectionError as a try failure point.
// Empty literals allocate nothing and are never sites.
//
// Rules:
//   - rules/collections/collections.md — §15.1A(5)
//   - rules/memory/allocation.md — §10(6)(MD-137), §24
//   - rules/errors/panic.md — §13(1)(MD-137)
func (a *Analyzer) reportSetLiteralConstructions() {
	literals := make([]*ast.SetLiteral, 0, len(a.setLiteralSites))
	for literal := range a.setLiteralSites {
		literals = append(literals, literal)
	}
	sort.SliceStable(literals, func(left, right int) bool {
		l, r := a.setLiteralSites[literals[left]].token, a.setLiteralSites[literals[right]].token
		if l.File != r.File {
			return l.File < r.File
		}
		if l.Line != r.Line {
			return l.Line < r.Line
		}
		return l.Column < r.Column
	})
	for _, literal := range literals {
		site := a.setLiteralSites[literal]
		plan := a.resolvedSetLiterals[literal]
		plan.Protected = a.protectedSetLiterals[literal]
		a.resolvedSetLiterals[literal] = plan
		if site.reachable {
			a.callGraph.addArenaEffect(site.callable, ArenaEffectSite{Kind: ArenaEffectCollectionGrowth, Source: site.token, MayAllocate: true})
		}
		if !plan.Allocation.Available {
			profile := plan.Allocation.Profile
			if profile == "" {
				profile = "unresolved"
			}
			a.addErrorAtTokenWithMetadata(site.token, diagnostics.CollectionGrowthWithoutAllocationContext,
				"Use an empty set, a bounded set filled at run time, or a target profile with an allocation context.",
				"set literal construction needs an allocation context, but target profile %q provides none; use an empty set or a target profile with an allocation context", profile)
			continue
		}
		if !plan.Protected && site.reachable {
			a.callGraph.addEffect(site.callable, EffectSite{Kind: EffectMayPanicCollectionConstruction, Source: site.token,
				PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonCollectionConstructionFailure}})
		}
	}
}

// setLiteralTarget resolves the set identity a literal constructs: its
// explicit type, or an expected set type. An expected non-set type never
// turns braces into that type; the literal then infers on its own and the
// enclosing initialization reports the mismatch.
// Rules: rules/foundations/grammar.md — §72A(3); rules/types/types.md — §17.5(MD-137).
func (a *Analyzer) setLiteralTarget(expr *ast.SetLiteral) (Type, bool) {
	if expr.Type != nil {
		typ, ok := a.resolveType(expr.Type)
		if !ok || typ.Kind == InvalidType {
			return Type{Kind: InvalidType}, false
		}
		if !isDefaultableEmptySetType(typ) {
			a.addErrorAtToken(expr.Token, "%s is not a set type; a set literal needs set[T] or set[T, Capacity]", typeDisplayName(typ))
			return Type{Kind: InvalidType}, false
		}
		return typ, true
	}
	expected, ok := a.expectedExpressionTypes[expr]
	if !ok || !isDefaultableEmptySetType(expected) {
		return Type{Kind: InvalidType}, false
	}
	return setLiteralCarrier(expected), true
}

// setLiteralCarrier keeps a named set derivation as the literal's type while
// exposing its element type argument.
// Rules: rules/types/default_values.md — §31A, "Named types".
func setLiteralCarrier(typ Type) Type {
	base := typ
	seen := map[*Type]bool{}
	for base.NamedBase != nil && !seen[base.NamedBase] {
		seen[base.NamedBase] = true
		base = *base.NamedBase
	}
	if len(typ.TypeArgs) == 0 {
		typ.TypeArgs = base.TypeArgs
	}
	return typ
}

// isContextualSetLiteral reports an untyped set literal, which takes its
// set identity from an expected type when one exists (MD-027 machinery).
// Rules: rules/types/types.md — §17.5(MD-137).
func isContextualSetLiteral(expr ast.Expression) bool {
	literal, ok := expr.(*ast.SetLiteral)
	return ok && literal.Type == nil && !literal.Invalid
}

// isEmptyContextualSetLiteral reports `{}`, which has no standalone type.
// Rules: rules/types/types.md — §17.5(MD-137).
func isEmptyContextualSetLiteral(expr ast.Expression) bool {
	literal, ok := expr.(*ast.SetLiteral)
	return ok && literal.Type == nil && !literal.Invalid && len(literal.Elements) == 0
}

// SetLiteralFact is the compiler-owned tooling view of one set literal: its
// resolved type, whether it is empty (an allocation-free value) and, for a
// nonempty literal, its construction plan with try protection.
// Rules: rules/collections/collections.md — §15.1A; MD-137 § 9(4).
type SetLiteralFact struct {
	Type  Type
	Empty bool
	Plan  *ResolvedSetLiteralPlan
}

// SetLiteralFactAt resolves the set literal whose first token (`{` or
// `set`) is at the given source position. Rules: rules/tooling/lsp.md — "Hover".
func (a *Analyzer) SetLiteralFactAt(file string, line int, column int) (SetLiteralFact, bool) {
	if a == nil {
		return SetLiteralFact{}, false
	}
	for expr, typ := range a.expressionTypes {
		literal, ok := expr.(*ast.SetLiteral)
		if !ok || literal.Token.File != file || literal.Token.Line != line || literal.Token.Column != column || typ.Kind == InvalidType {
			continue
		}
		fact := SetLiteralFact{Type: typ, Empty: len(literal.Elements) == 0}
		if plan, planned := a.ResolvedSetLiteralPlanOf(literal); planned {
			fact.Plan = &plan
		}
		return fact, true
	}
	return SetLiteralFact{}, false
}
