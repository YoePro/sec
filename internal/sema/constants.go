package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema/constant"
)

// constantIntegerValue adapts pure integer evaluation for Sema consumers.
// Rules: rules/foundations/operators.md — Integer arithmetic.
func constantIntegerValue(expr ast.Expression) (*big.Int, bool) {
	return constant.Integer(expr)
}

func (a *Analyzer) integerConstantValue(expr ast.Expression) (*big.Int, bool) {
	return a.integerConstantValueUsing(expr, a.constInts)
}

func (a *Analyzer) integerConstantValueUsing(expr ast.Expression, bindings map[string]*big.Int) (*big.Int, bool) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		value, ok := bindings[expr.Value]
		if !ok {
			return nil, false
		}
		return new(big.Int).Set(value), true
	case *ast.MemberExpression:
		// Type constants are module bindings; only an array length supplies
		// constants of other modules.
		if expr.Property == nil {
			return nil, false
		}
		path, ok := typePathFromExpression(expr)
		if !ok {
			return nil, false
		}
		value, ok := bindings[path]
		if !ok {
			return nil, false
		}
		return new(big.Int).Set(value), true
	case *ast.ConversionExpression:
		value, known := a.integerConstantValueUsing(expr.Value, bindings)
		if !known {
			return nil, false
		}
		// A unit conversion changes the coordinate (units.md § 22.5(1)).
		return a.convertedUnitInteger(expr, value)
	case *ast.BitExtractionExpression:
		// bit[N](value) is value mod 2^N as the non-negative remainder
		// (types.md "Explicit low-bit extraction").
		width, widthKnown := a.integerConstantValueUsing(expr.Width, bindings)
		value, valueKnown := a.integerConstantValueUsing(expr.Value, bindings)
		if !widthKnown || !valueKnown || width.Sign() <= 0 || width.Cmp(big.NewInt(MaximumBitExtractionWidth)) > 0 {
			return nil, false
		}
		modulus := new(big.Int).Lsh(big.NewInt(1), uint(width.Int64()))
		return new(big.Int).Mod(value, modulus), true
	case *ast.CallExpression:
		if a.isExplicitConversionExpression(expr) {
			value, known := a.integerConstantValueUsing(expr.Arguments[0], bindings)
			if known {
				value, known = a.convertedUnitInteger(expr, value)
			}
			if !known {
				return nil, false
			}
			return a.convertedRegisterConstant(expr, value)
		}
		return nil, false
	case *ast.PrefixExpression:
		if expr.Operator == "+" {
			return a.integerConstantValueUsing(expr.Right, bindings)
		}
		if expr.Operator != "-" {
			return nil, false
		}
		value, ok := a.integerConstantValueUsing(expr.Right, bindings)
		if !ok {
			return nil, false
		}
		return value.Neg(value), true
	case *ast.InfixExpression:
		left, ok := a.integerConstantValueUsing(expr.Left, bindings)
		if !ok {
			return nil, false
		}

		right, ok := a.integerConstantValueUsing(expr.Right, bindings)
		if !ok {
			return nil, false
		}

		return constant.IntegerBinary(expr.Operator, left, right)
	case *ast.FloatLiteral:
		return a.IntegerValueOfLiteral(expr)
	default:
		return constantIntegerValue(expr)
	}
}

func isNumericLiteral(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.IntegerLiteral, *ast.FloatLiteral:
		return true
	case *ast.PrefixExpression:
		return (expr.Operator == "+" || expr.Operator == "-") && isNumericLiteral(expr.Right)
	default:
		return false
	}
}

func decimalLiteralValue(expr ast.Expression) (DecimalValue, bool) {
	lexeme := ""

	switch expr := expr.(type) {
	case *ast.IntegerLiteral, *ast.FloatLiteral:
		var suffix string
		lexeme, suffix = ast.SplitNumericLiteralSuffix(expr.TokenLiteral())
		if suffix == "t" || suffix == "r" {
			return DecimalValue{}, false
		}
	case *ast.PrefixExpression:
		if expr.Operator == "+" {
			return decimalLiteralValue(expr.Right)
		}
		if expr.Operator != "-" {
			return DecimalValue{}, false
		}

		value, ok := decimalLiteralValue(expr.Right)
		if !ok {
			return DecimalValue{}, false
		}

		value.Coefficient = new(big.Int).Neg(value.Coefficient)
		return value, true
	default:
		return DecimalValue{}, false
	}

	if integer, ok := ast.ParseIntegerFormNumericLiteralLexeme(expr.TokenLiteral()); ok {
		return DecimalValue{Coefficient: integer}, true
	}

	// MD-066 § 3(7): the literal keeps the signed scale its spelling implies
	// (`1.20` scale 2, `1e3` scale -3), moved only to the closest exact legal
	// int32 scale; the coefficient width is checked per target.
	coefficient, scale, ok := constant.DecimalLiteral(ast.NormalizeNumericLiteralLexeme(lexeme))
	if !ok {
		return DecimalValue{}, false
	}
	coefficient, legalScale, ok := constant.FitDecimal(coefficient, scale, 0)
	if !ok {
		return DecimalValue{}, false
	}
	return DecimalValue{Coefficient: coefficient, Scale: legalScale}, true
}

func (a *Analyzer) assignmentIntegerValue(name string, stmt *ast.AssignmentStatement) (*big.Int, bool) {
	right, ok := a.integerConstantValue(stmt.Value)
	if !ok {
		return nil, false
	}

	if stmt.Operator == "=" {
		return right, true
	}

	current, ok := a.constInts[name]
	if !ok {
		return nil, false
	}

	result := new(big.Int)
	switch stmt.Operator {
	case "+=":
		return result.Add(current, right), true
	case "-=":
		return result.Sub(current, right), true
	case "*=":
		return result.Mul(current, right), true
	default:
		return nil, false
	}
}

func (a *Analyzer) setConstInt(name string, expr ast.Expression) {
	if symbol, exists := a.symbols.lookup(name); exists {
		symbol.TransientConstant = a.constantConditionReferencesMutableBinding(expr)
		a.setEnumBindingConstant(&symbol, expr)
		a.symbols.set(name, symbol)
	}
	value, ok := a.integerConstantValue(expr)
	if !ok || !a.constantTracked(name) {
		delete(a.constInts, name)
		return
	}

	a.constInts[name] = new(big.Int).Set(value)
}

func (a *Analyzer) updateAssignedConstInt(name string, stmt *ast.AssignmentStatement) {
	a.advanceFirstIterationValue(name, stmt, false)
	value, ok := a.assignmentIntegerValue(name, stmt)
	if ok && stmt.Operator != "=" {
		// An overflowing compound assignment fails at run time (S1023); no
		// value of the target's type follows it.
		if symbol, exists := a.symbols.lookup(name); exists {
			if representation, _, known := a.integerRepresentation(symbol.Type); known && representation.MinInteger != nil && representation.MaxInteger != nil &&
				(value.Cmp(representation.MinInteger) < 0 || value.Cmp(representation.MaxInteger) > 0) {
				ok = false
			}
		}
	}
	if !ok || !a.constantTracked(name) {
		delete(a.constInts, name)
		return
	}

	a.constInts[name] = new(big.Int).Set(value)
}

// recordComparisonConstantOperand publishes the scope-correct value of a
// comparison operand that is a named compile-time constant: a non-literal
// integer expression whose value Sema proves without depending on a mutable
// or transient binding. Literals carry their own value and are not recorded.
//
// Rules:
//   - rules/analysis/pitfall_analysis.md — "Tautological interval conditions"
//   - rules/control-flow/flowcontrol_if.md — §20 "Constant conditions and unreachable code"
func (a *Analyzer) recordComparisonConstantOperand(operand ast.Expression) {
	if operand == nil || isNumericLiteral(operand) {
		return
	}
	if value, ok := a.constantConditionIntegerValue(operand); ok {
		a.comparisonConstantOperands[operand] = value
	}
}
