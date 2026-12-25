package sema

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// constantConditionIntegerValue accepts only integer constants whose local
// dependencies are immutable. The general constInts map also tracks the
// current value of mutable locals for bounds checks; treating that transient
// first-iteration value as loop-invariant would make reachability unsound.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §20 "Constant conditions and unreachable code"
//   - rules/control-flow/flowcontrol_while.md — §19 "Constant conditions"
func (a *Analyzer) constantConditionIntegerValue(expression ast.Expression) (*big.Int, bool) {
	if a.constantConditionReferencesMutableBinding(expression) {
		return nil, false
	}
	return a.integerConstantValue(expression)
}

// constantConditionReferencesMutableBinding rejects mutable local dependencies
// before a current-value integer fact is promoted to a compile-time path fact.
// The dependency is transitive: an immutable binding initialized from a
// mutable binding's current value (`let r := counter % 4` inside a loop) is
// as transient as the mutable binding itself. A target-dependent size is no
// path fact of the source either.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §20 "Constant conditions and unreachable code"
//   - rules/control-flow/flowcontrol_while.md — §19 "Constant conditions"
func (a *Analyzer) constantConditionReferencesMutableBinding(expression ast.Expression) bool {
	switch expression := expression.(type) {
	case *ast.Identifier:
		symbol, exists := a.symbols.lookup(expression.Value)
		// A mutable working binding that the function never assigns,
		// mutably borrows, or captures keeps its value for its whole
		// lifetime, like an immutable binding (stableBindingsOf).
		return exists && (symbol.Mutable && !a.currentStableBindings[expression.Value] || symbol.TransientConstant)
	case *ast.MemberExpression:
		// A size depends on the selected target: a branch that is impossible
		// for this target may be the one another target takes.
		_, _, size := a.sizeOfConstant(expression, nil)
		return size
	case *ast.BitExtractionExpression:
		return a.constantConditionReferencesMutableBinding(expression.Value)
	case *ast.ConversionExpression:
		return a.constantConditionReferencesMutableBinding(expression.Value)
	case *ast.CallExpression:
		if !a.isExplicitConversionExpression(expression) || len(expression.Arguments) != 1 {
			return false
		}
		return a.constantConditionReferencesMutableBinding(expression.Arguments[0])
	case *ast.PrefixExpression:
		return a.constantConditionReferencesMutableBinding(expression.Right)
	case *ast.InfixExpression:
		return a.constantConditionReferencesMutableBinding(expression.Left) ||
			a.constantConditionReferencesMutableBinding(expression.Right)
	default:
		return false
	}
}

// constantBooleanValue consumes shared semantic CTE bool values before the
// established local-integer control-flow proofs. Mutable/transient dependencies
// never become invariant facts through the shared evaluator. Short-circuit
// operators may prove a result from their left operand alone; otherwise both
// operands must be compile-time known. Unknown expressions remain runtime
// conditions and receive no reachability claim.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §20 "Constant conditions and unreachable code"
//   - rules/control-flow/flowcontrol_while.md — §19 "Constant conditions"
//   - rules/tooling/diagnostics.md — §21 "Proven unreachable and dead code"
//   - rules/compiler/compile_time_evaluation.md — §2(3), "SemanticCompileTimeRequiredContext"
func (a *Analyzer) constantBooleanValue(expression ast.Expression) (bool, bool) {
	if !a.constantConditionReferencesMutableBinding(expression) {
		value, outcome := a.semanticCompileTimeConstant(expression)
		if outcome == compileTimeEvaluated && value.Kind == BoolType {
			return value.Bool, true
		}
	}
	switch expression := expression.(type) {
	case *ast.BooleanLiteral:
		return expression.Value, true
	case *ast.PrefixExpression:
		if expression.Operator != "!" {
			return false, false
		}
		value, known := a.constantBooleanValue(expression.Right)
		return !value, known
	case *ast.InfixExpression:
		switch expression.Operator {
		case "&&":
			left, known := a.constantBooleanValue(expression.Left)
			if !known {
				return false, false
			}
			if !left {
				return false, true
			}
			return a.constantBooleanValue(expression.Right)
		case "||":
			left, known := a.constantBooleanValue(expression.Left)
			if !known {
				return false, false
			}
			if left {
				return true, true
			}
			return a.constantBooleanValue(expression.Right)
		case "==", "!=":
			if left, leftKnown := a.constantBooleanValue(expression.Left); leftKnown {
				if right, rightKnown := a.constantBooleanValue(expression.Right); rightKnown {
					equal := left == right
					return equal == (expression.Operator == "=="), true
				}
			}
		}

		left, leftKnown := a.constantConditionIntegerValue(expression.Left)
		right, rightKnown := a.constantConditionIntegerValue(expression.Right)
		if !leftKnown || !rightKnown {
			return false, false
		}
		comparison := left.Cmp(right)
		switch expression.Operator {
		case "==":
			return comparison == 0, true
		case "!=":
			return comparison != 0, true
		case "<":
			return comparison < 0, true
		case "<=":
			return comparison <= 0, true
		case ">":
			return comparison > 0, true
		case ">=":
			return comparison >= 0, true
		}
	}
	return false, false
}

// diagnoseConstantConditionUnreachableBlock reports a branch or loop body
// excluded by a proven compile-time boolean condition as S3002 at its first
// statement. Empty blocks remain valid, and ordinary block analysis still runs
// for independent source diagnostics.
//
// Rules:
//   - rules/tooling/diagnostics.md — §21 "Proven unreachable and dead code", §21(2a)
//   - rules/control-flow/flowcontrol_if.md — §20 "Constant conditions and unreachable code"
//   - rules/control-flow/flowcontrol_while.md — §19 "Constant conditions"
func (a *Analyzer) diagnoseConstantConditionUnreachableBlock(block *ast.BlockStatement, region string) {
	a.diagnoseUnreachableBlock(block, diagnostics.UnreachableBranch,
		fmt.Sprintf("The constant condition makes this %s impossible. Remove it or change the condition.", region))
}

// diagnoseUnreachableBlock reports the first statement of a proven
// unreachable branch, loop body or case under code. An empty block has no
// unreachable statement and is not reported (flowcontrol_if.md §20).
//
// Rules:
//   - rules/tooling/diagnostics.md — §§21(2a), 21(6), 24(1)
func (a *Analyzer) diagnoseUnreachableBlock(block *ast.BlockStatement, code string, help string) {
	if block == nil || len(block.Statements) == 0 {
		return
	}
	label := "unreachable branch"
	if code == diagnostics.UnreachableArm {
		label = "unreachable case"
	}
	a.addErrorAtTokenWithMetadata(statementToken(block.Statements[0]), code, help, "%s", label)
}
