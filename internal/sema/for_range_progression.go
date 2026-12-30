package sema

import (
	"maps"
	"math/big"
	"slices"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// RangeStepDirection is what is known about the sign of an explicit step.
type RangeStepDirection string

const (
	RangeStepAscending  RangeStepDirection = "ascending"
	RangeStepDescending RangeStepDirection = "descending"
	// RangeStepRuntime is a step whose sign the running program decides.
	RangeStepRuntime RangeStepDirection = "runtime"
)

// ResolvedForRangeProgression describes how a numeric range advances: its
// direction, whether the step is still to be checked against zero, and the
// arithmetic and comparisons of the type it is computed in, keyed by operator.
//
// Type is the type of the range; a named number is computed in its
// Carrier, and Contracts then constructs each value the loop yields. The
// addition is that of the named type, so a value that breaks a contract the
// progression does not prove panics when it is yielded.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 24, 26, 28–29;
// rules/types/contracts.md — § 13.1.
type ResolvedForRangeProgression struct {
	Type          Type
	Carrier       Type
	Direction     RangeStepDirection
	StepMayBeZero bool
	Contracts     ResolvedNamedContractConversion
	// DecimalChecks are the value contracts of a fixed-scale decimal range; its
	// Range contracts have no bounds left to test.
	DecimalChecks []FixedScaleDecimalCheck
	Operators     map[string]ResolvedOperator
}

// recordForRangeProgression publishes the progression of an accepted range and
// the checks it leaves to the running program: a step that may be zero, and
// contracts the progression does not prove.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 24, 26, 28–29;
// rules/errors/panic.md — BoundsFailure, ContractFailure.
func (a *Analyzer) recordForRangeProgression(stmt *ast.ForStatement, bounds *ast.RangeExpression, element Type) {
	delete(a.resolvedForRangeProgressions, stmt)
	integer := isIntegerType(element)
	if !integer && (stmt.Step == nil || element.Kind != FloatType && element.Kind != DecimalType) {
		return
	}
	plan := ResolvedForRangeProgression{Type: semanticSnapshotType(element), Direction: RangeStepRuntime, StepMayBeZero: true, Operators: map[string]ResolvedOperator{}}
	step := big.NewRat(1, 1)
	known := stmt.Step == nil
	if !known {
		step, known = a.constantRationalValue(stmt.Step)
	}
	switch {
	case known && step.Sign() == 0:
		return
	case known:
		plan.StepMayBeZero = false
		plan.Direction = RangeStepAscending
		if step.Sign() < 0 {
			plan.Direction = RangeStepDescending
		}
	case integer:
		if element.Kind == UintType {
			plan.Direction = RangeStepAscending
		}
		if minimum, maximum, ok := a.integerInterval(stmt.Step); ok && minimum != nil && maximum != nil {
			if minimum.Sign() > 0 {
				plan.Direction, plan.StepMayBeZero = RangeStepAscending, false
			} else if maximum.Sign() < 0 {
				plan.Direction, plan.StepMayBeZero = RangeStepDescending, false
			}
		}
	}
	plan.Carrier = plan.Type
	if element.Named {
		plan.Carrier = floatCarrierOf(element)
		// The number below a quantity: every value has the unit of the range.
		plan.Carrier.Unit, plan.Carrier.Dimension, plan.Carrier.UnitSemantics = "", Dimension{}, UnitSemantics{}
		plan.Contracts = ResolvedNamedContractConversion{SourceType: plan.Carrier, CarrierType: plan.Carrier, TargetType: plan.Type, ErrorType: a.types["ContractError"]}
		if _, fixed := fixedDecimalScaleContract(element); fixed && element.Kind == DecimalType {
			plan.Contracts.Predicates, plan.Contracts.ContractProofs = nil, nil
			plan.DecimalChecks, plan.Contracts.Unavailable = FixedScaleDecimalChecksOf(element)
			for index := range plan.DecimalChecks {
				if check := &plan.DecimalChecks[index]; check.Kind == "Range" {
					// Every value between two valid bounds is in the range.
					check.Low, check.High = nil, nil
				}
			}
		} else if hasContracts(element) {
			a.completeScalarContractPlan(&plan.Contracts, plan.Carrier, true, nil)
			plan.Contracts.ContractProofs = namedContractProofs(plan.Contracts, nil)
			if known {
				proveRangeProgression(&plan.Contracts, step)
			} else {
				proveRangeProgression(&plan.Contracts, nil)
			}
		}
	}
	for _, operator := range []string{"+", "-", "*", "<", "<=", ">", ">=", "=="} {
		result := plan.Carrier
		if operator[0] == '<' || operator[0] == '>' || operator[0] == '=' {
			result = Type{Name: "bool", Kind: BoolType}
		}
		if resolved, ok := a.sameTypeOperator(plan.Carrier, operator, result); ok {
			plan.Operators[operator] = resolved
		}
	}
	if a.resolvedForRangeProgressions == nil {
		a.resolvedForRangeProgressions = map[*ast.ForStatement]ResolvedForRangeProgression{}
	}
	a.resolvedForRangeProgressions[stmt] = plan
	a.recordRangeProgressionEffects(stmt, bounds, plan)
}

// proveRangeProgression discharges the contracts that every value between two
// valid bounds satisfies: a value range has no gaps, and a divisor or a parity
// survives a step that keeps it. A nil step is one known only at run time.
// Rules: rules/errors/runtime_checks.md — Static proof and check elimination;
// rules/types/contracts.md — § 13.1.
func proveRangeProgression(plan *ResolvedNamedContractConversion, step *big.Rat) {
	keeps := func(divisor *big.Int) bool {
		return step != nil && step.IsInt() && divisor != nil && divisor.Sign() != 0 && new(big.Int).Rem(step.Num(), divisor).Sign() == 0
	}
	for index := range plan.ContractProofs {
		proof := &plan.ContractProofs[index]
		if proof.Class != ContractRuntimeCheck || proof.EffectiveIndex >= len(plan.TargetType.Contracts) {
			continue
		}
		proven := false
		switch contract := plan.TargetType.Contracts[proof.EffectiveIndex].(type) {
		case RangeContract:
			proven = true
		case MultipleOfContract:
			proven = plan.CarrierType.Kind != FloatType && keeps(contract.Value)
		case MarkerContract:
			proven = (contract.Name == "odd" || contract.Name == "even") && keeps(big.NewInt(2))
		}
		if proven {
			proof.Class = ContractProvenTrue
		}
	}
}

// recordRangeProgressionEffects publishes the panics a range can end in. A
// zero step is invalid (§ 26) and one found while the program runs has no
// value to return it in.
// Rules: rules/control-flow/flowcontrol_for.md — § 26;
// rules/errors/panic.md — BoundsFailure, ContractFailure, § 21 "@noPanic".
func (a *Analyzer) recordRangeProgressionEffects(stmt *ast.ForStatement, bounds *ast.RangeExpression, plan ResolvedForRangeProgression) {
	if a.summaryPass {
		return
	}
	if stmt.Step != nil {
		source := stmt.StepToken
		a.callGraph.removeEffect(a.currentCallable, EffectMayPanicBounds, source)
		if plan.StepMayBeZero && a.callGraphPathReachable {
			a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicBounds, Source: source, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonBoundsFailure}})
		}
	}
	if plan.Carrier.Kind == DecimalType {
		// The next value of a decimal range may need more digits than the type has.
		a.callGraph.removeEffect(a.currentCallable, EffectMayPanicArithmetic, bounds.Token)
		if a.callGraphPathReachable {
			a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicArithmetic, Source: bounds.Token, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonArithmeticOverflow}})
		}
	}
	a.callGraph.removeEffect(a.currentCallable, EffectMayPanicContract, bounds.Token)
	mayFail := ResolvedConstrainedUpdate{Contracts: plan.Contracts}.contractsMayFail()
	for _, check := range plan.DecimalChecks {
		mayFail = mayFail || check.Kind != "Range"
	}
	if mayFail && a.callGraphPathReachable {
		a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicContract, Source: bounds.Token, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonContractFailure}})
		a.noteUncheckedContract(bounds.Token, "each value of the range", plan.Type)
	}
}

// constantRationalValue is the exact value of a finite compile-time number.
// Rules: rules/control-flow/flowcontrol_for.md — § 26 "compile-time known".
func (a *Analyzer) constantRationalValue(expr ast.Expression) (*big.Rat, bool) {
	if value, ok := decimalLiteralValue(expr); ok && value.Scale >= -4096 && value.Scale <= 4096 {
		power := new(big.Int).Exp(big.NewInt(10), big.NewInt(max(int64(value.Scale), -int64(value.Scale))), nil)
		if value.Scale < 0 {
			return new(big.Rat).SetInt(power.Mul(power, value.Coefficient)), true
		}
		return new(big.Rat).SetFrac(value.Coefficient, power), true
	}
	constant, outcome := a.semanticCompileTimeConstant(expr)
	switch {
	case outcome != compileTimeEvaluated:
		return nil, false
	case constant.Exact != nil:
		return constant.Exact, true
	case constant.Integer != nil:
		return new(big.Rat).SetInt(constant.Integer), true
	}
	return nil, false
}

// ResolvedForRangeProgressionOf returns the progression of an accepted numeric
// range loop.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 24, 26, 28.
func (a *Analyzer) ResolvedForRangeProgressionOf(stmt *ast.ForStatement) (ResolvedForRangeProgression, bool) {
	if a == nil || stmt == nil {
		return ResolvedForRangeProgression{}, false
	}
	plan, ok := a.resolvedForRangeProgressions[stmt]
	plan.Operators = maps.Clone(plan.Operators)
	plan.Contracts = ResolvedConstrainedUpdate{Contracts: plan.Contracts}.clone().Contracts
	plan.DecimalChecks = slices.Clone(plan.DecimalChecks)
	return plan, ok
}
