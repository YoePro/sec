package sema

import (
	"math/big"
	"sec/internal/ast"
)

// roundedDecimalConstant applies an exact affine unit transform and one integer
// rounding without expanding powers proportional to extreme int32 scales.
// A tiny nonzero perturbation is compared with rational rounding boundaries;
// a huge magnitude is rejected only beyond every rounded target value.
// Unavailable bounds stay unproven, never a fabricated rounded constant.
// Rules: rules/types/units.md — "Explicit rounding";
// rules/types/types.md — §25(7),(10–11); MD-066 §§2,3(7).
func roundedDecimalConstant(value DecimalValue, factor, offset *big.Rat, mode string, minimum, maximum *big.Int) (rounded *big.Int, known, outside bool) {
	numerator := new(big.Int).Mul(value.Coefficient, factor.Num())
	if numerator.Sign() == 0 {
		rounded, known = roundRat(offset, mode)
		return rounded, known, false
	}
	if value.Scale >= -4096 && value.Scale <= 4096 {
		exact, ok := decimalValueRat(value)
		if !ok {
			return nil, false, false
		}
		transformed := new(big.Rat).Add(new(big.Rat).Mul(exact, factor), offset)
		rounded, known = roundRat(transformed, mode)
		return rounded, known, false
	}
	if value.Scale > 0 {
		// Every integer/half-integer boundary distinct from offset is at
		// least 1/(2*offset.Denom) away. A perturbation below 1/(4*D)
		// therefore has the same rounded result as that signed epsilon,
		// including offset exactly on a boundary and directed rounding at 0.
		denominator := new(big.Int).Lsh(new(big.Int).Set(offset.Denom()), 2)
		bound := new(big.Int).Mul(new(big.Int).Abs(numerator), denominator)
		if int64(value.Scale) >= int64(bound.BitLen()) {
			epsilon := new(big.Rat).SetFrac(big.NewInt(int64(numerator.Sign())), denominator)
			rounded, known = roundRat(new(big.Rat).Add(offset, epsilon), mode)
			return rounded, known, false
		}
		return nil, false, false
	}
	if minimum == nil || maximum == nil {
		return nil, false, false
	}
	// |delta| > max(|min|,|max|) + |offset| + 2 lies outside the target
	// for every rounding mode. 10^k > 2^k bounds it using bit lengths;
	// factor.Denom is included, so a unit scale never gets ignored.
	magnitude := new(big.Int).Abs(minimum)
	if high := new(big.Int).Abs(maximum); high.Cmp(magnitude) > 0 {
		magnitude = high
	}
	magnitude.Add(magnitude, big.NewInt(2))
	limit := new(big.Int).Mul(magnitude, offset.Denom())
	limit.Add(limit, new(big.Int).Abs(offset.Num()))
	limit.Mul(limit, factor.Denom())
	if -int64(value.Scale) >= int64(limit.BitLen()) {
		return nil, true, true
	}
	return nil, false, false
}

// exactQuantityDecimalValue reads an unchanged unit coordinate independently
// from scalar decimal folding. Implicitly transformed bindings keep their saved
// rational coordinate; no raw source coefficient is substituted for it.
// Rules: rules/types/units.md — "Explicit rounding", "Exact fixed conversions";
// rules/mlir/packages/sec-mlir-dialect_package21.md — §§23–26.
func (a *Analyzer) exactQuantityDecimalValue(expr ast.Expression) (DecimalValue, bool) {
	if prefix, ok := expr.(*ast.PrefixExpression); ok {
		if prefix.Operator != "+" && prefix.Operator != "-" {
			return DecimalValue{}, false
		}
		exact, known := a.exactQuantityDecimalValue(prefix.Right)
		if known && prefix.Operator == "-" {
			exact.Coefficient = new(big.Int).Neg(exact.Coefficient)
		}
		return exact, known
	}
	if quantity, ok := expr.(*ast.QuantityLiteral); ok {
		expr = quantity.Value
	}
	if identifier, ok := expr.(*ast.Identifier); ok {
		if symbol, found := a.symbols.lookup(identifier.Value); found && !symbol.Mutable && !symbol.Volatile && symbol.QuantityDecimalExact != nil {
			return DecimalValue{Coefficient: new(big.Int).Set(symbol.QuantityDecimalExact.Coefficient), Scale: symbol.QuantityDecimalExact.Scale}, true
		}
	}
	return a.decimalExactConstant(expr)
}
