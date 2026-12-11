package sema

import (
	"math"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// FloatCheckedGetterPlan is Sema's detached plan for a value-producing float
// getter (Abs, Floor, Ceiling, Truncate, Round) on a constrained type whose
// resolved type-level contracts the result can violate: the candidate is
// computed in the carrier, every effective contract is checked in
// declaration order, and the public value is Result[T, ContractError] with
// ContractError.Violation { Kind, DeclarationIndex } for the first violated
// contract. Unavailable names a predicate the runtime plan cannot represent.
//
// Rules:
//   - rules/library/core-library.md — § 9.4(4)
//   - rules/types/contracts.md — § 13.1, Amendment MD-150
//   - rules/corrections/applied/md150-float-core-members-correction-20261125-20261128.md — § 4(1)–(6)
type FloatCheckedGetterPlan struct {
	Member       string
	ReceiverType Type
	CarrierType  Type
	ResultType   Type
	Predicates   []ResolvedContractPredicate
	Unavailable  string
}

// floatGetterResult applies one value-producing float getter with the P20
// semantics of the carrier (Round is nearest, ties to even).
// Rules: rules/library/core-library.md — § 9.4(4).
func floatGetterResult(member string, value float64) float64 {
	switch member {
	case "Abs":
		return math.Abs(value)
	case "Floor":
		return math.Floor(value)
	case "Ceiling":
		return math.Ceil(value)
	case "Truncate":
		return math.Trunc(value)
	case "Round":
		return math.RoundToEven(value)
	}
	return value
}

// floatValueAdmitted reports that a carrier value satisfies every effective
// contract of typ. A non-finite value is admitted only without range or
// finite contracts and when every membership set names it by spelling.
// Rules: rules/types/contracts.md — § 13.1; rules/library/core-library.md — § 9.4(4).
func floatValueAdmitted(typ Type, value float64) bool {
	constant, outcome := compileTimeFloatValue(value, typ.FloatBits)
	if outcome != compileTimeEvaluated {
		return false
	}
	if constant.Exact != nil {
		return defaultConstantSatisfies(typ, constant)
	}
	for _, contract := range typ.Contracts {
		switch c := contract.(type) {
		case RangeContract:
			return false
		case MarkerContract:
			if c.Name == "finite" {
				return false
			}
		case MembershipContract:
			named := false
			for _, member := range c.Values {
				named = named || member.Exact == nil && member.Lexeme == constant.Lexeme
			}
			if !named {
				return false
			}
		}
	}
	return true
}

// floatGetterCanViolate decides from the resolved type-level contracts alone
// whether a getter can produce a value outside T: every admitted membership
// value is mapped, otherwise the convex admitted interval [Min, Max] (the
// contract-derived extrema) is mapped through the monotone rounding getters
// or through Abs, whose image of an interval spanning zero starts at zero.
// A receiver-specific proof never changes this decision.
// Rules: rules/library/core-library.md — § 9.4(4); correction § 4(2)–(3).
func floatGetterCanViolate(typ Type, member string) bool {
	for _, contract := range typ.Contracts {
		membership, ok := contract.(MembershipContract)
		if !ok {
			continue
		}
		for _, value := range membership.Values {
			number, ok := floatConstantValue(value)
			if !ok || !floatValueAdmitted(typ, number) {
				continue
			}
			if !floatValueAdmitted(typ, floatGetterResult(member, number)) {
				return true
			}
		}
		return false
	}
	low, lowOK := contractDerivedFloatConstant(typ, "Min")
	high, highOK := contractDerivedFloatConstant(typ, "Max")
	if !lowOK || !highOK || low.Restriction != "" || high.Restriction != "" {
		// No admitted finite value: the getter has no receiver to apply to.
		return false
	}
	lower, _ := low.Value.Exact.Float64()
	upper, _ := high.Value.Exact.Float64()
	images := []float64{floatGetterResult(member, lower), floatGetterResult(member, upper)}
	if member == "Abs" && lower < 0 && upper > 0 {
		images = []float64{0, math.Max(-lower, upper)}
	}
	for _, image := range images {
		if !floatValueAdmitted(typ, image) {
			return true
		}
	}
	return false
}

// floatConstantValue returns the carrier value of a float compile-time
// constant, including the non-finite spellings.
// Rules: rules/library/core-library.md — § 9.4(4).
func floatConstantValue(value DefaultConstant) (float64, bool) {
	if value.Exact != nil {
		number, _ := value.Exact.Float64()
		return number, true
	}
	switch value.Lexeme {
	case "+Inf":
		return math.Inf(1), true
	case "-Inf":
		return math.Inf(-1), true
	case "NaN":
		return math.NaN(), true
	}
	return 0, false
}

// inferFloatCheckedGetter types a value-producing getter of a constrained
// float. When the type-level contracts make failure impossible the ordinary
// member path keeps T; otherwise the read is Result[T, ContractError], a
// compile-time constant receiver whose result violates a contract is the
// existing value-violates-contract diagnostic, and the runtime plan is
// recorded for Semantic IR. It never yields an unchecked T.
// Rules: rules/library/core-library.md — § 9.4(4); rules/types/contracts.md — § 13.1.
func (a *Analyzer) inferFloatCheckedGetter(expr *ast.MemberExpression, receiver Type, member CompilerKnownMember) (Type, bool) {
	if !strings.HasPrefix(member.ID, "CKM-FLOAT-") || !floatCoreValueProperty(member.Name) || !hasContracts(receiver) {
		return Type{}, false
	}
	if !floatGetterCanViolate(receiver, member.Name) {
		return Type{}, false
	}
	contractError, known := a.types["ContractError"]
	if !known {
		a.addErrorAtToken(expr.Property.Token, "%s.%s needs the core ContractError type", typeDisplayName(receiver), member.Name)
		return Type{Kind: InvalidType}, true
	}
	result := Type{Name: "Result", Kind: ResultType, TypeArgs: []Type{receiver, contractError}}
	plan := FloatCheckedGetterPlan{Member: member.Name, ReceiverType: receiver, CarrierType: floatCarrierOf(receiver), ResultType: result}
	format := uint16(receiver.FloatBits)
	if format != 32 && format != 64 {
		plan.Unavailable = "float carrier without a resolved binary format"
	}
	for index, contract := range receiver.Contracts {
		if plan.Unavailable != "" {
			break
		}
		predicate := ResolvedContractPredicate{DeclarationIndex: index, FormatBits: format}
		plan.Unavailable = floatContractPredicate(&predicate, contract)
		plan.Predicates = append(plan.Predicates, predicate)
	}
	if a.floatCheckedGetters == nil {
		a.floatCheckedGetters = map[*ast.MemberExpression]FloatCheckedGetterPlan{}
	}
	a.floatCheckedGetters[expr] = plan
	a.checkConstantFloatGetter(expr, receiver, member.Name)
	return result, true
}

// checkConstantFloatGetter applies the existing constant-evaluation contract
// diagnostic when the receiver is a compile-time constant whose getter result
// violates a contract of T (correction § 4(4)).
func (a *Analyzer) checkConstantFloatGetter(expr *ast.MemberExpression, receiver Type, member string) {
	constant, outcome := a.semanticCompileTimeConstant(expr.Object)
	if outcome != compileTimeEvaluated {
		return
	}
	value, ok := floatConstantValue(constant)
	if !ok {
		return
	}
	candidate := floatGetterResult(member, value)
	for _, contract := range receiver.Contracts {
		single := receiver
		single.Contracts = []Contract{contract}
		if floatValueAdmitted(single, candidate) {
			continue
		}
		a.addContractError(expr.Property.Token, contract, diagnostics.ValueViolatesContract,
			"The getter result must satisfy every contract of the named type; convert to the carrier explicitly for the unconstrained value, for example "+typeDisplayName(floatCarrierOf(receiver))+"(value)."+member+".",
			"%s.%s of %s is %s, which violates a contract of %s", typeDisplayName(receiver), member, formatFloatValue(value), formatFloatValue(candidate), typeDisplayName(receiver))
		return
	}
}

// floatCarrierOf strips nominal layers down to the float carrier.
// Rules: rules/library/core-library.md — § 9.4(1).
func floatCarrierOf(typ Type) Type {
	for typ.Named && typ.NamedBase != nil {
		typ = *typ.NamedBase
	}
	return typ
}

// formatFloatValue spells a carrier value for diagnostics.
// Rules: rules/library/core-library.md — § 9.4(4).
func formatFloatValue(value float64) string {
	constant, _ := compileTimeFloatValue(value, 64)
	return constant.Lexeme
}

// FloatCheckedGetterPlanOf returns the recorded plan of a checked float getter.
// Rules: rules/library/core-library.md — § 9.4(4).
func (a *Analyzer) FloatCheckedGetterPlanOf(expr *ast.MemberExpression) (FloatCheckedGetterPlan, bool) {
	if a == nil || expr == nil {
		return FloatCheckedGetterPlan{}, false
	}
	plan, ok := a.floatCheckedGetters[expr]
	if !ok {
		return FloatCheckedGetterPlan{}, false
	}
	plan.Predicates = append([]ResolvedContractPredicate(nil), plan.Predicates...)
	return plan, true
}
