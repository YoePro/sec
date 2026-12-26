package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/layout"
	"sec/internal/lexer"
)

// DecimalConversionRepresentation retains the canonical carrier and layout
// requirement identity without exposing resolver-owned mutable records.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§25–26.
type DecimalConversionRepresentation struct {
	Kind                       string
	CoefficientBits, ScaleBits int
	LayoutRequirement          string
	LayoutPlan                 layout.CompilationPlanLayoutKey
}

// ResolvedDecimalConversionPlan is the recorded exact-or-fail or explicitly
// rounded conversion, including compact mathematical source evidence. Constant
// is the exact source rational when bounded; DecimalConstant preserves legal
// extreme scales without expanding powers of ten. RoundedConstant is the final
// integer after the affine transform and one rounding. Unavailable preserves a
// pre-existing producer boundary: a consumer must reject it, never skip unit or
// contract obligations. ProvenExact means the conversion has no remaining
// failure guard (a selected rounding need not preserve the source value).
// SourceType/TargetType retain detached declared contracts.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§9–10,23–26;
// rules/types/types.md — §25(7),(9–11); rules/types/units.md — Explicit rounding.
type ResolvedDecimalConversionPlan struct {
	SourceType, TargetType                        Type
	SourceBits, TargetBits                        int
	PlanWidthBits                                 uint16
	SourceRepresentation, TargetRepresentation    DecimalConversionRepresentation
	Location, SourceLocation                      lexer.Token
	SourceLexeme, SourceKind, ScalePolicy         string
	Constant                                      *big.Rat
	DecimalConstant                               *DecimalValue
	RoundedConstant, SourceMinimum, SourceMaximum *big.Int
	RoundedMinimum, RoundedMaximum                *big.Int
	TargetDecimalConstant                         *DecimalValue
	FloatCategory                                 string
	RoundingMode                                  string
	Factor, Offset                                *big.Rat
	ProvenExact, RuntimeCheck                     bool
	ContractCheck                                 bool
	Proof                                         string
	Failures                                      []ConversionFailureKind
	Checks                                        []string
	ErrorType                                     Type
	Unavailable                                   string
}

// recordDecimalConversionPlan publishes only successfully resolved conversion
// syntax, never literal shaping or a lookalike function call. Existing numeric, rounding and named
// contract producers own classification; queries only clone this record.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§23–26.
func (a *Analyzer) recordDecimalConversionPlan(expr ast.Expression, target Type) {
	delete(a.resolvedDecimalConversionPlans, expr)
	if target.Kind == InvalidType || target.Kind == "" {
		return
	}
	var operand ast.Expression
	switch node := expr.(type) {
	case *ast.CallExpression:
		if len(node.Arguments) < 1 {
			return
		}
		operand = node.Arguments[0]
		if len(node.Arguments) != 1 {
			if _, ok := a.roundedConversions[expr]; !ok {
				return
			}
		}
	case *ast.ConversionExpression:
		operand = node.Value
	default:
		return
	}
	if _, rounded := a.roundedConversions[expr]; !rounded && isNumericLiteral(operand) && !explicitDecimalLiteral(operand) {
		return
	}
	source, ok := a.ResolvedTypeOf(operand)
	if _, unwrapped := a.tryUnwrappedReceivers[operand]; unwrapped && source.Kind == ResultType && len(source.TypeArgs) == 2 {
		source = source.TypeArgs[0]
	}
	if !ok || (!decimalTarget(source) && !decimalTarget(target)) ||
		!(isNumericType(source) || source.Kind == BoolType) || !(isNumericType(target) || target.Kind == BoolType) {
		return
	}
	plan := ResolvedDecimalConversionPlan{
		SourceType: source, TargetType: target, SourceBits: a.numericConversionPlanBits(source), TargetBits: a.numericConversionPlanBits(target),
		PlanWidthBits: a.ScalarPlanWidthBits(), Location: expressionToken(expr), SourceLocation: expressionToken(operand),
		SourceKind: string(source.Kind), ScalePolicy: "exact-or-fail", Factor: big.NewRat(1, 1), Offset: new(big.Rat),
		ErrorType: a.types["ConversionError"],
	}
	for _, side := range []struct {
		typ Type
		out *DecimalConversionRepresentation
	}{{source, &plan.SourceRepresentation}, {target, &plan.TargetRepresentation}} {
		if decimalTarget(side.typ) {
			representation := a.DecimalRepresentationPlanOf(side.typ)
			*side.out = DecimalConversionRepresentation{Kind: representation.Kind, CoefficientBits: representation.CoefficientBits, ScaleBits: representation.ScaleBits, LayoutRequirement: representation.LayoutRequirement}
			if representation.Layout != nil {
				side.out.LayoutPlan = representation.Layout.Plan
			}
		}
	}
	if decimalTarget(source) {
		plan.SourceBits = plan.SourceRepresentation.CoefficientBits
	}
	if decimalTarget(target) {
		plan.TargetBits = plan.TargetRepresentation.CoefficientBits
	}
	if literal, yes := a.DecimalLiteralPlanFor(operand, source); yes {
		plan.SourceLexeme = literal.Lexeme
	}
	if value, known := a.exactQuantityDecimalValue(operand); source.Kind == DecimalType && known {
		plan.DecimalConstant = &value
		plan.Constant, _ = decimalValueRat(value)
	} else if source.Kind == FloatType {
		if value, known := a.numericFloatConstantOf(operand, source); known {
			plan.FloatCategory = value.special
			if plan.SourceBits != 0 {
				plan.Constant = value.value
			}
		}
	} else if isIntegerType(source) {
		if low, high, known := a.scalarValueInterval(operand, source); known {
			plan.SourceMinimum, plan.SourceMaximum = low, high
			if low.Cmp(high) == 0 {
				plan.Constant = new(big.Rat).SetInt(low)
			}
		}
	}
	if rounded, yes := a.roundedConversions[expr]; yes {
		plan.RoundingMode, plan.ScalePolicy = rounded.Mode, "exact-affine-then-one-rounding"
		plan.Factor, plan.Offset, plan.RoundedConstant = rounded.Factor, rounded.Offset, rounded.Constant
		plan.RoundedMinimum, plan.RoundedMaximum = rounded.Minimum, rounded.Maximum
		plan.RuntimeCheck = rounded.Checked
		if checked, yes := a.checkedConversions[expr]; yes {
			plan.Failures = append([]ConversionFailureKind(nil), checked.failures...)
			if len(plan.Failures) == 0 {
				plan.Failures = []ConversionFailureKind{checked.failure}
			}
		}
		if rounded.Constant != nil {
			plan.Proof = "rounded-constant"
		} else if !rounded.Checked {
			plan.Proof = "rounded-value-interval"
		}
	} else {
		plan.Failures, _ = a.numericConversionMayFail(target, source, operand)
		if failures, known := a.primitiveNumericConstantFailures(target, source, operand); known && len(failures) == 0 {
			plan.Failures = nil
		}
		unit, planned := a.explicitUnitConversions[expr]
		planned = planned && !unit.Literal
		if planned {
			// The unit plan judges the converted coordinate.
			plan.Failures = append([]ConversionFailureKind(nil), unit.Failures...)
		}
		plan.RuntimeCheck = len(plan.Failures) != 0
		if !plan.RuntimeCheck {
			plan.Proof = "source-domain"
			if sameConcreteType(source, target) {
				plan.Proof = "identity"
			} else if target.Kind == BoolType {
				plan.Proof = "boolean-total"
			} else if plan.Constant != nil || plan.DecimalConstant != nil {
				plan.Proof = "constant"
			} else if plan.SourceMinimum != nil {
				plan.Proof = "value-interval"
			}
		}
		// Retain canonical unit coordinates but do not claim a primitive proof
		// proves a different coordinate or materializes a missing unit conversion.
		if hasUnitSemantics(source) && hasUnitSemantics(target) {
			factor, offset, fixed := unitConversionCoordinates(effectiveUnitSemantics(source), effectiveUnitSemantics(target))
			if planned && unit.Factor != nil {
				factor, offset, fixed = unit.Factor, unit.Offset, true
			}
			if !fixed {
				plan.Unavailable = "decimal unit conversion has no fixed affine plan"
			} else {
				plan.Factor, plan.Offset = factor, offset
				if factor.Cmp(big.NewRat(1, 1)) != 0 || offset.Sign() != 0 {
					plan.Unavailable = "exact decimal unit conversion requires a resolved coordinate guard"
				}
			}
		}
	}
	for _, failure := range plan.Failures {
		plan.Checks = append(plan.Checks, string(failure))
	}
	if len(target.Contracts) != 0 {
		plan.Checks = append(plan.Checks, "declared-contracts-after-intrinsic")
		if call, yes := expr.(*ast.CallExpression); yes {
			plan.ContractCheck = a.runtimeContractConversion(call)
			if contract, found := a.resolvedNamedContractConversions[call]; found && contract.Unavailable != "" {
				plan.Unavailable = contract.Unavailable
			}
		}
	}
	if call, yes := expr.(*ast.CallExpression); yes {
		if value, found := a.decimalConstantConversions[call]; found {
			plan.TargetDecimalConstant = &value
		}
	}
	if len(target.Contracts) != 0 && plan.RoundingMode != "" {
		plan.ContractCheck = true
		plan.Unavailable = "decimal conversion requires resolved target contract predicates"
	}
	if _, genericSyntax := expr.(*ast.ConversionExpression); genericSyntax && len(target.Contracts) != 0 && !sameConcreteType(source, target) {
		plan.ContractCheck = true
		plan.Unavailable = "decimal conversion requires resolved target contract predicates"
	}
	if plan.ContractCheck {
		plan.RuntimeCheck = true
		plan.Failures = append(plan.Failures, ConversionFailureContract)
	}
	plan.ProvenExact = !plan.RuntimeCheck && plan.Unavailable == ""
	if plan.Unavailable != "" {
		plan.Proof = ""
	}
	if a.resolvedDecimalConversionPlans == nil {
		a.resolvedDecimalConversionPlans = map[ast.Expression]ResolvedDecimalConversionPlan{}
	}
	a.resolvedDecimalConversionPlans[expr] = cloneDecimalConversionPlan(plan)
}

// ResolvedDecimalConversionPlanOf reads an already published record. It performs
// no inference, token parsing, type resolution, proof or cache publication.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26.
func (a *Analyzer) ResolvedDecimalConversionPlanOf(expr ast.Expression) (ResolvedDecimalConversionPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedDecimalConversionPlan{}, false
	}
	plan, ok := a.resolvedDecimalConversionPlans[expr]
	if !ok {
		return ResolvedDecimalConversionPlan{}, false
	}
	return cloneDecimalConversionPlan(plan), true
}

// cloneDecimalConversionPlan owns every mutable scalar proof and type fact.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26.
func cloneDecimalConversionPlan(plan ResolvedDecimalConversionPlan) ResolvedDecimalConversionPlan {
	plan.SourceType, plan.TargetType = decimalConversionTypeSnapshot(plan.SourceType), decimalConversionTypeSnapshot(plan.TargetType)
	plan.ErrorType = snapshotStaticVariantType(plan.ErrorType)
	plan.Constant, plan.Factor, plan.Offset = cloneRat(plan.Constant), cloneRat(plan.Factor), cloneRat(plan.Offset)
	if plan.DecimalConstant != nil {
		value := *plan.DecimalConstant
		value.Coefficient = cloneConversionInteger(value.Coefficient)
		plan.DecimalConstant = &value
	}
	plan.RoundedConstant = cloneConversionInteger(plan.RoundedConstant)
	plan.SourceMinimum, plan.SourceMaximum = cloneConversionInteger(plan.SourceMinimum), cloneConversionInteger(plan.SourceMaximum)
	plan.RoundedMinimum, plan.RoundedMaximum = cloneConversionInteger(plan.RoundedMinimum), cloneConversionInteger(plan.RoundedMaximum)
	if plan.TargetDecimalConstant != nil {
		value := *plan.TargetDecimalConstant
		value.Coefficient = cloneConversionInteger(value.Coefficient)
		plan.TargetDecimalConstant = &value
	}
	plan.Failures = append([]ConversionFailureKind(nil), plan.Failures...)
	plan.Checks = append([]string(nil), plan.Checks...)
	return plan
}

// decimalConversionTypeSnapshot retains numeric/unit identities and exact
// declared scalar contracts in owned data, without retaining declaration ASTs.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§24–26;
// rules/types/contracts.md — §§6,13,16.
func decimalConversionTypeSnapshot(typ Type) Type {
	result := shapedAlgebraTypeSnapshot(typ)
	if typ.NamedBase != nil {
		base := decimalConversionTypeSnapshot(*typ.NamedBase)
		result.NamedBase = &base
	}
	result.Contracts = snapshotContracts(typ.Contracts)
	return result
}

// snapshotContracts copies the effective contracts of a type into owned data.
// Rules: rules/types/contracts.md — §§ 6, 13, 16.
func snapshotContracts(contracts []Contract) []Contract {
	if len(contracts) == 0 {
		return nil
	}
	result := make([]Contract, len(contracts))
	for index, contract := range contracts {
		switch c := contract.(type) {
		case RangeContract:
			c.Min, c.Max = cloneConversionInteger(c.Min), cloneConversionInteger(c.Max)
			c.ExactMin, c.ExactMax = cloneRat(c.ExactMin), cloneRat(c.ExactMax)
			if c.MinDecimal != nil {
				v := *c.MinDecimal
				v.Coefficient = cloneConversionInteger(v.Coefficient)
				c.MinDecimal = &v
			}
			if c.MaxDecimal != nil {
				v := *c.MaxDecimal
				v.Coefficient = cloneConversionInteger(v.Coefficient)
				c.MaxDecimal = &v
			}
			result[index] = c
		case MembershipContract:
			c.Values = append([]DefaultConstant(nil), c.Values...)
			for i, value := range c.Values {
				c.Values[i] = cloneStaticScalar(value)
			}
			result[index] = c
		case MultipleOfContract:
			c.Value = cloneConversionInteger(c.Value)
			result[index] = c
		case LengthContract:
			c.Value = cloneConversionInteger(c.Value)
			result[index] = c
		default:
			result[index] = contract
		}
	}
	return result
}
