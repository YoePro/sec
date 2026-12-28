package sema

import (
	"math/big"

	"sec/internal/ast"
)

// validateResolvedIntegerLiterals checks every integer literal at its final
// contextual type, also one no declared target checked: an inferred generic
// argument, an operand, an element or an assigned value. A literal that was
// already reported at its position keeps that one diagnostic.
// Rules: rules/types/types.md — int and uint; rules/foundations/operators.md —
// contextual integer literals.
func (a *Analyzer) validateResolvedIntegerLiterals() {
	literals := make([]ast.Expression, 0)
	negated := map[ast.Expression]bool{}
	for expr := range a.expressionTypes {
		if typ := a.integerLiteralType(expr); typ.Kind != IntType && typ.Kind != UintType {
			continue
		}
		switch expr := expr.(type) {
		case *ast.IntegerLiteral:
			literals = append(literals, expr)
		case *ast.PrefixExpression:
			// `-9223372036854775808` is checked as the negated value.
			if literal, ok := expr.Right.(*ast.IntegerLiteral); ok && expr.Operator == "-" {
				literals = append(literals, expr)
				negated[literal] = true
			}
		}
	}
	sortExpressionsBySource(literals)
	reported := map[[3]any]bool{}
	for _, err := range a.errors {
		reported[[3]any{err.File, err.Line, err.Column}] = true
	}
	for _, literal := range literals {
		token := expressionToken(literal)
		if negated[literal] || reported[[3]any{token.File, token.Line, token.Column}] {
			continue
		}
		if value, ok := integerLiteralValue(literal); ok {
			a.checkIntegerValueRange(a.literalStorageRange(a.integerLiteralType(literal)), value, token)
		}
	}
}

// integerLiteralValue is the exact value of a literal or its negation.
// Rules: rules/types/types.md — int and uint.
func integerLiteralValue(expr ast.Expression) (*big.Int, bool) {
	if prefix, ok := expr.(*ast.PrefixExpression); ok {
		value, known := integerLiteralValue(prefix.Right)
		if !known {
			return nil, false
		}
		return new(big.Int).Neg(value), true
	}
	return ast.ParseIntegerLiteralLexeme(expr.TokenLiteral())
}

// literalStorageRange is the storage range of an integer type without its
// contracts. The default int and uint have the width of the target.
// Rules: rules/types/types.md — int and uint.
func (a *Analyzer) literalStorageRange(typ Type) Type {
	if typ.MinInteger == nil || typ.MaxInteger == nil {
		typ = a.types[typ.Name]
	}
	typ.Contracts = nil
	return typ
}

// noteIntegerLiteralContext records the type a constant integer expression is
// used at, for the literals in it. The context decides their range, and one
// that is not an integer type checks the value by its own rules.
// Rules: rules/types/types.md — "Context shaping", § 17.1(2).
func (a *Analyzer) noteIntegerLiteralContext(expr ast.Expression, target Type) {
	if _, constant := a.integerConstantValue(expr); constant {
		a.noteConstantOperands(expr, target)
	}
}

// noteConstantOperands gives every literal of a constant expression the type
// the expression is used at. A shift count keeps its own.
// Rules: rules/foundations/operators.md — §§ 17(2)-(4), 97.
func (a *Analyzer) noteConstantOperands(expr ast.Expression, target Type) {
	switch expr := expr.(type) {
	case *ast.IntegerLiteral:
		if !suffixFamilyIncludes(expr.Suffix(), target) {
			return
		}
	case *ast.QuantityLiteral:
		a.noteConstantOperands(expr.Value, target)
	case *ast.PrefixExpression:
		a.noteConstantOperands(expr.Right, target)
	case *ast.InfixExpression:
		if isArithmeticOperator(expr.Operator) {
			a.noteConstantOperands(expr.Left, target)
			a.noteConstantOperands(expr.Right, target)
		}
		return
	default:
		return
	}
	if a.integerLiteralContexts == nil {
		a.integerLiteralContexts = map[ast.Expression]Type{}
	}
	a.integerLiteralContexts[expr] = target
}

// suffixFamilyIncludes reports whether a literal with this family suffix can be
// shaped to target. The suffix selects a family and never a width.
// Rules: rules/types/types.md — § 14(5).
func suffixFamilyIncludes(suffix string, target Type) bool {
	switch suffix {
	case "":
		return true
	case "i":
		return target.Kind == IntType
	case "u":
		return target.Kind == UintType
	}
	return false
}

// integerLiteralType is the type a literal is used at: that of its context, or
// the one it was given alone.
// Rules: rules/types/types.md — § 17.1.
func (a *Analyzer) integerLiteralType(expr ast.Expression) Type {
	if target, known := a.integerLiteralContexts[expr]; known {
		return target
	}
	return a.expressionTypes[expr]
}
