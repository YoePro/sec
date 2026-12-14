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
// Rules: rules/types/types.md — "Context shaping", "int and uint";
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
	}
	if fraction, ok := operand.(*ast.FloatLiteral); ok && isDecimal && typeID != integerCarrierOf(fb.owner.module.Types, typeID) {
		// A signed decimal literal shaped to a quantity or named decimal is
		// its exact value in that type (a plain decimal keeps Sema's fold).
		decimal, err := parseDecimalFor(fraction.Token.Lexeme, fb.decimalBits(typeID))
		if err != nil {
			return builtValue{}, false
		}
		if sign < 0 {
			decimal.Coefficient = new(big.Int).Neg(decimal.Coefficient)
		}
		decimal.Lexeme = expr.String()
		if decimal, err = fb.shapeDecimalToType(decimal, typeID); err != nil {
			return builtValue{}, false
		}
		return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: locationFromExpression(expr)}, typeID), true
	}
	literal, ok := operand.(*ast.IntegerLiteral)
	if !ok {
		return builtValue{}, false
	}
	value, ok := ast.ParseIntegerLiteralLexeme(literal.Token.Lexeme)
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
