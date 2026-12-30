package semantic

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildSignedIntegerLiteral materializes the complete signed literal in its
// Sema-validated contextual destination. In particular, the minimum signed
// value must not become an unrepresentable positive constant followed by a
// runtime negation. Runtime operators and nonliteral expressions retain their
// canonical checked operation plans. A decimal destination (also a quantity
// or named type over a decimal) takes the exact value at scale 0. A signed
// quantity literal in its own quantity type is the signed numeric literal.
// Rules: rules/types/types.md — "Context shaping", § 17.4(5), "int and uint";
// rules/compiler/semantic_ir.md — §11 "Constants";
// rules/memory/layout.md — §18(1–3); rules/types/units.md — § 16(3), (5).
func (fb *functionBuilder) buildSignedIntegerLiteral(expr ast.Expression, typeID TypeID) (builtValue, bool) {
	prefix, ok := expr.(*ast.PrefixExpression)
	if !ok || prefix.Operator != "+" && prefix.Operator != "-" {
		return builtValue{}, false
	}
	carrier, found := fb.owner.module.Types.Lookup(typeID)
	for found && carrier.Kind == TypeNamed {
		carrier, found = fb.owner.module.Types.Lookup(carrier.Base)
	}
	isDecimal := found && (carrier.Kind == TypeDecimal || carrier.Kind == TypeDecimal128)
	if !found || carrier.Kind != TypeInt && carrier.Kind != TypeUint && !isDecimal {
		return builtValue{}, false
	}
	sign := 1
	var operand ast.Expression = prefix
	for {
		nested, ok := operand.(*ast.PrefixExpression)
		if !ok {
			break
		}
		if nested.Operator != "+" && nested.Operator != "-" {
			return builtValue{}, false
		}
		if nested.Operator == "-" {
			sign = -sign
		}
		operand = nested.Right
	}
	throughQuantity := false
	if quantity, ok := operand.(*ast.QuantityLiteral); ok {
		// -250<ms> in its own quantity type is the signed literal of that
		// quantity (units.md § 16(3), (5)); another type is a conversion.
		resolved, typed := fb.owner.analyzer.ResolvedTypeOf(quantity)
		if !typed {
			return builtValue{}, false
		}
		if own, err := fb.owner.internType(resolved); err != nil || own != typeID {
			return builtValue{}, false
		}
		operand = quantity.Value
		throughQuantity = true
	}
	if isDecimal && !throughQuantity && decimalSpelledLiteral(operand) {
		// Sema's plan of the whole signed spelling negates before it fits
		// the coefficient, so the most negative coefficient
		// (-170141183460469231731687303715884105728m in decimal128) never
		// needs its unrepresentable positive operand (P21 § 35).
		decimal, err := fb.decimalFromLiteralPlan(expr, typeID)
		if err != nil {
			return builtValue{}, false
		}
		decimal.Lexeme = expr.String()
		return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: locationFromExpression(expr)}, typeID), true
	}
	if fraction, ok := operand.(*ast.FloatLiteral); ok && isDecimal {
		// A signed decimal literal is its exact value in the contextual
		// decimal type, quantity or named decimal: `-<35 digits>e3m` passed
		// to a decimal128 parameter has no decimal (64-bit) operand to
		// negate, so it is never built as a narrower negation.
		decimal, err := fb.decimalFromLiteralPlan(fraction, typeID)
		if err != nil {
			return builtValue{}, false
		}
		if sign < 0 {
			decimal.Coefficient = new(big.Int).Neg(decimal.Coefficient)
		}
		decimal.Lexeme = expr.String()
		return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: locationFromExpression(expr)}, typeID), true
	}
	var value *big.Int
	switch literal := operand.(type) {
	case *ast.IntegerLiteral:
		value, ok = ast.ParseIntegerLiteralLexeme(literal.Token.Lexeme)
	case *ast.FloatLiteral:
		// `int(-3.0)`: Sema gave the literal the integer type.
		value, ok = fb.owner.analyzer.IntegerValueOfLiteral(literal)
	default:
		ok = false
	}
	if !ok {
		return builtValue{}, false
	}
	value = new(big.Int).Set(value)
	if sign < 0 {
		value.Neg(value)
	}
	if isDecimal {
		// A signed integer literal shaped to a decimal (or a quantity or
		// named type over one) is the exact decimal value at scale 0.
		decimal, err := fb.decimalFromSemaConstant(sema.DefaultConstant{Decimal: &sema.DecimalValue{Coefficient: value}, Lexeme: expr.String()}, typeID)
		if err != nil {
			return builtValue{}, false
		}
		return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: locationFromExpression(expr)}, typeID), true
	}
	return fb.result(Operation{Kind: OpConstInt, Integer: value, Location: locationFromExpression(expr)}, typeID), true
}

// decimalSpelledLiteral reports a literal spelled in decimal form: a
// fractional or exponent spelling, or an integer spelling with the m suffix.
// A plain integer spelling keeps the exact scale-0 path.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 7–8, 35.
func decimalSpelledLiteral(operand ast.Expression) bool {
	switch literal := operand.(type) {
	case *ast.FloatLiteral:
		return true
	case *ast.IntegerLiteral:
		_, suffix := ast.SplitNumericLiteralSuffix(literal.Token.Lexeme)
		return suffix == "m"
	}
	return false
}
