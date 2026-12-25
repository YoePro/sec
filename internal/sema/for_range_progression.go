package sema

import (
	"maps"
	"math/big"

	"sec/internal/ast"
)

// ResolvedForRangeProgression describes how an explicitly stepped float or
// decimal range advances: its direction and the type's own arithmetic and
// comparisons, keyed by operator.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 26, 28–29.
type ResolvedForRangeProgression struct {
	Type      Type
	Ascending bool
	Operators map[string]ResolvedOperator
}

// recordForRangeProgression publishes the progression of an accepted float or
// decimal range whose step has a compile-time sign.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 26, 28.
func (a *Analyzer) recordForRangeProgression(stmt *ast.ForStatement, element Type) {
	delete(a.resolvedForRangeProgressions, stmt)
	if stmt.Step == nil || element.Kind != FloatType && element.Kind != DecimalType {
		return
	}
	step, known := a.constantRationalValue(stmt.Step)
	if !known || step.Sign() == 0 {
		return
	}
	plan := ResolvedForRangeProgression{Type: semanticSnapshotType(element), Ascending: step.Sign() > 0, Operators: map[string]ResolvedOperator{}}
	for _, operator := range []string{"+", "-", "*", "<", "<=", ">", ">="} {
		result := element
		if operator[0] == '<' || operator[0] == '>' {
			result = Type{Name: "bool", Kind: BoolType}
		}
		if resolved, ok := a.sameTypeOperator(element, operator, result); ok {
			plan.Operators[operator] = resolved
		}
	}
	if a.resolvedForRangeProgressions == nil {
		a.resolvedForRangeProgressions = map[*ast.ForStatement]ResolvedForRangeProgression{}
	}
	a.resolvedForRangeProgressions[stmt] = plan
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

// ResolvedForRangeProgressionOf returns the progression of a float or decimal
// range loop with a compile-time step.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 26, 28.
func (a *Analyzer) ResolvedForRangeProgressionOf(stmt *ast.ForStatement) (ResolvedForRangeProgression, bool) {
	if a == nil || stmt == nil {
		return ResolvedForRangeProgression{}, false
	}
	plan, ok := a.resolvedForRangeProgressions[stmt]
	plan.Operators = maps.Clone(plan.Operators)
	return plan, ok
}
