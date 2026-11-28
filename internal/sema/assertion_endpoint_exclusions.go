package sema

import (
	"math/big"
	"sec/internal/ast"
)

// refineIntegerEndpointExclusions removes excluded endpoints, including the
// false continuation of `if n == 0 { return }`. Interior holes cannot narrow an
// interval. Repeating reaches exclusions exposed by another bound/exclusion;
// each successful step removes one of finitely many represented constants.
// Rules: rules/errors/runtime_checks.md — Static proof and check elimination;
// rules/analysis/stack_analysis.md — §22(3).
func (a *Analyzer) refineIntegerEndpointExclusions(subject string, low, high *big.Int) {
	for low.Cmp(high) <= 0 {
		changed := false
		for _, active := range a.activeConditionFacts {
			if !a.assertionFactValid(active) || active.fact.Condition == nil {
				continue
			}
			truth := active.fact.Kind != ConditionFactLogicalRHSFalse
			if a.conditionExcludesInteger(active.fact.Condition, subject, low, truth) {
				low.Add(low, big.NewInt(1))
				changed = true
			}
			if low.Cmp(high) <= 0 && a.conditionExcludesInteger(active.fact.Condition, subject, high, truth) {
				high.Sub(high, big.NewInt(1))
				changed = true
			}
		}
		if !changed {
			return
		}
	}
}

// conditionExcludesInteger proves a single forbidden integer from a dominating
// equality/inequality or logical condition. Disjunctive paths must all exclude
// it; one branch's exclusion never becomes an unconditional fact.
// Rules: rules/errors/runtime_checks.md — Static proof and check elimination;
// rules/foundations/operators.md — Boolean operators and comparisons.
func (a *Analyzer) conditionExcludesInteger(condition ast.Expression, subject string, value *big.Int, truth bool) bool {
	if prefix, ok := condition.(*ast.PrefixExpression); ok && prefix.Operator == "!" {
		return a.conditionExcludesInteger(prefix.Right, subject, value, !truth)
	}
	infix, ok := condition.(*ast.InfixExpression)
	if !ok {
		return false
	}
	if infix.Operator == "&&" || infix.Operator == "||" {
		left := a.conditionExcludesInteger(infix.Left, subject, value, truth)
		right := a.conditionExcludesInteger(infix.Right, subject, value, truth)
		if (infix.Operator == "&&") == truth {
			return left || right
		}
		return left && right
	}
	if !((infix.Operator == "!=") && truth || infix.Operator == "==" && !truth) {
		return false
	}
	var constant ast.Expression
	if name, pure := relationOperandSpelling(infix.Left); pure && name == subject {
		constant = infix.Right
	} else if name, pure := relationOperandSpelling(infix.Right); pure && name == subject {
		constant = infix.Left
	} else {
		return false
	}
	integer, known := a.constantConditionIntegerValue(constant)
	return known && integer.Cmp(value) == 0
}
