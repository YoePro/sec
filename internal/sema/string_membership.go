package sema

import (
	"slices"

	"sec/internal/ast"
)

// provenStringDomain returns the finite set of values a runtime string can
// have at this point. The proof is an explicit conversion of a string-backed
// enum value, an immutable binding of a proven string, or a dominating
// comparison with string constants on the path.
//
// Rules:
//   - rules/declarations/enums.md — §12.5 "Enum to string", §12.6 "String to string-backed enum"
//   - rules/errors/panic.md — §15.8(1) proof on every path
func (a *Analyzer) provenStringDomain(source ast.Expression) ([]string, bool) {
	if constant, known := a.stringConstantText(source); known {
		return []string{constant}, true
	}
	switch source := source.(type) {
	case *ast.CallExpression:
		if source == nil || len(source.Arguments) != 1 {
			return nil, false
		}
		conversion, explicit := a.ResolvedEnumConversionOf(source)
		if !explicit || conversion.Kind != ResolvedEnumToString {
			return nil, false
		}
		return enumStringDomain(conversion.EnumType), true
	case *ast.Identifier:
		if source == nil {
			return nil, false
		}
		symbol, exists := a.symbols.lookup(source.Value)
		if !exists || symbol.Volatile || symbol.Type.Kind != StringType {
			return nil, false
		}
		domain, known := symbol.stringDomain, symbol.stringDomain != nil && !symbol.Mutable
		for index, active := range a.activeConditionFacts {
			if a.inDeferBlock && index < a.deferFactBase || active.fact.Condition == nil ||
				active.fact.Kind == ConditionFactLogicalRHSFalse || !active.proofTracked || !a.assertionFactValid(active) {
				continue
			}
			if values, proven := a.stringConditionDomain(active.fact.Condition, source.Value); proven {
				if known {
					values = slices.DeleteFunc(slices.Clone(domain), func(value string) bool { return !slices.Contains(values, value) })
				}
				domain, known = values, true
			}
		}
		return domain, known
	}
	return nil, false
}

// enumStringDomain lists the declared value classes of a string-backed enum.
// Rules: rules/declarations/enums.md — §§5, 12.6.
func enumStringDomain(enum Type) []string {
	values := []string{}
	for _, constant := range enum.EnumConsts {
		if constant.StringValue != nil && !slices.Contains(values, *constant.StringValue) {
			values = append(values, *constant.StringValue)
		}
	}
	return values
}

// stringConstantText evaluates an ordinary compile-time string.
// Rules: rules/declarations/enums.md — §12.6.
func (a *Analyzer) stringConstantText(source ast.Expression) (string, bool) {
	constant, outcome := a.semanticCompileTimeConstant(source)
	if outcome != compileTimeEvaluated || constant.Kind != StringType || constant.NominalText {
		return "", false
	}
	return constant.String, true
}

// stringConditionDomain returns the values binding can have where condition
// holds, when the condition limits them to a finite set.
// Rules: rules/declarations/enums.md — §12.6.
func (a *Analyzer) stringConditionDomain(condition ast.Expression, binding string) ([]string, bool) {
	infix, ok := condition.(*ast.InfixExpression)
	if !ok || infix == nil {
		return nil, false
	}
	switch infix.Operator {
	case "&&":
		left, leftKnown := a.stringConditionDomain(infix.Left, binding)
		right, rightKnown := a.stringConditionDomain(infix.Right, binding)
		if leftKnown && rightKnown {
			return slices.DeleteFunc(slices.Clone(left), func(value string) bool { return !slices.Contains(right, value) }), true
		}
		if leftKnown {
			return left, true
		}
		return right, rightKnown
	case "||":
		left, leftKnown := a.stringConditionDomain(infix.Left, binding)
		right, rightKnown := a.stringConditionDomain(infix.Right, binding)
		if !leftKnown || !rightKnown {
			return nil, false
		}
		return append(slices.Clone(left), right...), true
	case "==":
		for _, sides := range [][2]ast.Expression{{infix.Left, infix.Right}, {infix.Right, infix.Left}} {
			if identifier, ok := sides[0].(*ast.Identifier); ok && identifier != nil && identifier.Value == binding {
				if value, known := a.stringConstantText(sides[1]); known {
					return []string{value}, true
				}
			}
		}
	}
	return nil, false
}

// negatedStringCondition returns the condition that holds exactly when a pure
// comparison of string bindings with constants is false.
// Rules: rules/control-flow/flowcontrol_if.md — § 27 "Sema and flow-analysis requirements";
// rules/declarations/enums.md — §12.6.
func (a *Analyzer) negatedStringCondition(condition ast.Expression) (ast.Expression, bool) {
	if !a.pureStringCondition(condition) {
		return nil, false
	}
	return negatedIntegerCondition(condition), true
}

// pureStringCondition reports `==` and `!=` between string bindings and
// constants, joined by `&&` and `||`: evaluating it has no effect.
// Rules: rules/foundations/operators.md — equality, logical operators.
func (a *Analyzer) pureStringCondition(condition ast.Expression) bool {
	infix, ok := condition.(*ast.InfixExpression)
	if !ok || infix == nil {
		return false
	}
	switch infix.Operator {
	case "&&", "||":
		return a.pureStringCondition(infix.Left) && a.pureStringCondition(infix.Right)
	case "==", "!=":
		return a.pureStringOperand(infix.Left) && a.pureStringOperand(infix.Right)
	}
	return false
}

// pureStringOperand reports a string operand that is a constant or names a
// binding.
// Rules: rules/declarations/enums.md — § 12.6.
func (a *Analyzer) pureStringOperand(operand ast.Expression) bool {
	if typ, typed := a.expressionTypes[operand]; !typed || typ.Kind != StringType {
		return false
	}
	switch operand.(type) {
	case *ast.Identifier, *ast.StringLiteral:
		return true
	}
	return false
}

// switchMatchedStringCondition is the condition that holds on entry to a case
// body of a string switch: one of its constants equals the subject.
// Rules: rules/control-flow/flowcontrol_switch.md — value cases;
// rules/declarations/enums.md — §12.6.
func (a *Analyzer) switchMatchedStringCondition(subject ast.Expression, clause *ast.SwitchCase) (ast.Expression, bool) {
	if clause == nil || clause.Default || len(clause.Items) == 0 {
		return nil, false
	}
	var matched ast.Expression
	for _, item := range clause.Items {
		condition, ok := a.switchItemCondition(subject, item)
		if !ok || !a.pureStringCondition(condition) {
			return nil, false
		}
		if matched == nil {
			matched = condition
		} else {
			matched = &ast.InfixExpression{Token: clause.Token, Left: matched, Operator: "||", Right: condition}
		}
	}
	return matched, true
}
