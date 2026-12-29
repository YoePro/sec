package sema

import (
	"math"
	"math/big"
	"strings"

	"sec/internal/sema/constant"
)

// wideFloatBits reports the two formats of C's `long double` that no Sec float
// has.
// Rules: rules/platform/ffi.md — § 5.
func wideFloatBits(bits int) bool { return bits == 80 || bits == 128 }

// wideFloatConstant rounds an exact value once into an 80-bit or 128-bit
// format; negative tells the sign of a zero. An overflow has no compile-time
// value and is left to the runtime operation.
// Rules: rules/platform/ffi.md — § 5;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13-20, 82.
func wideFloatConstant(value *big.Rat, negative bool, bits int) (DefaultConstant, bool) {
	rounded, ok := constant.RoundWideFloat(value, uint16(bits))
	if !ok {
		return DefaultConstant{}, false
	}
	precision := uint(64)
	if bits == 128 {
		precision = 113
	}
	lexeme := new(big.Float).SetPrec(precision).SetRat(rounded).Text('g', -1)
	if rounded.Sign() == 0 && negative {
		lexeme = "-" + lexeme
	}
	return DefaultConstant{Kind: FloatType, FloatBits: bits, Lexeme: lexeme, Exact: rounded}, true
}

// wideFloatOperand is the finite value of an operand in a wide format and
// whether its sign bit is set.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13-20, 82.
func wideFloatOperand(value DefaultConstant, bits int) (DefaultConstant, bool, bool) {
	exact := value.Exact
	if exact == nil && value.Integer != nil {
		exact = new(big.Rat).SetInt(value.Integer)
	}
	if exact == nil {
		return DefaultConstant{}, false, false
	}
	negative := exact.Sign() < 0 || exact.Sign() == 0 && strings.HasPrefix(value.Lexeme, "-")
	rounded, ok := wideFloatConstant(exact, negative, bits)
	return rounded, negative, ok
}

// wideFloatArithmetic folds + - * / % with one rounding per operation, as the
// runtime does; the exact rational result is rounded once.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 13-20, 75, 82.
func wideFloatArithmetic(op string, left, right DefaultConstant, bits int) (DefaultConstant, compileTimeOutcome) {
	x, xNegative, xok := wideFloatOperand(left, bits)
	y, yNegative, yok := wideFloatOperand(right, bits)
	if !xok || !yok || (op == "/" || op == "%") && y.Exact.Sign() == 0 {
		return DefaultConstant{}, compileTimeNotConstant
	}
	result, negative := new(big.Rat), false
	switch op {
	case "+":
		result.Add(x.Exact, y.Exact)
		negative = xNegative && yNegative
	case "-":
		result.Sub(x.Exact, y.Exact)
		negative = xNegative && !yNegative
	case "*":
		result.Mul(x.Exact, y.Exact)
		negative = xNegative != yNegative
	case "/":
		result.Quo(x.Exact, y.Exact)
		negative = xNegative != yNegative
	case "%":
		quotient := new(big.Rat).Quo(x.Exact, y.Exact)
		whole := new(big.Rat).SetInt(new(big.Int).Quo(quotient.Num(), quotient.Denom()))
		result.Sub(x.Exact, whole.Mul(whole, y.Exact))
		negative = xNegative
	default:
		return DefaultConstant{}, compileTimeNotConstant
	}
	value, ok := wideFloatConstant(result, negative || result.Sign() < 0, bits)
	if !ok {
		return DefaultConstant{}, compileTimeNotConstant
	}
	return value, compileTimeEvaluated
}

// signedZero is zero with the given sign bit.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — § 20.
func signedZero(negative bool) float64 {
	if negative {
		return math.Copysign(0, -1)
	}
	return 0
}

// wideFloatConversion folds a proven exact conversion from or to a wide format.
// Rules: rules/types/types.md — §25(3–5,9–11).
func wideFloatConversion(value DefaultConstant, plan ResolvedNumericConversionPlan) (DefaultConstant, compileTimeOutcome) {
	negative := strings.HasPrefix(value.Lexeme, "-")
	exact := value.Exact
	if exact == nil && value.Integer != nil {
		exact = new(big.Rat).SetInt(value.Integer)
	}
	if exact == nil {
		return DefaultConstant{}, compileTimeNotConstant
	}
	if plan.TargetType.Kind == FloatType && wideFloatBits(plan.TargetBits) {
		if converted, ok := wideFloatConstant(exact, negative, plan.TargetBits); ok && converted.Exact.Cmp(exact) == 0 {
			return converted, compileTimeEvaluated
		}
		return DefaultConstant{}, compileTimeNotConstant
	}
	if plan.TargetType.Kind == FloatType && !ratExactInFloat(exact, plan.TargetBits) {
		return DefaultConstant{}, compileTimeNotConstant
	}
	if exact.Sign() == 0 {
		return floatConversionConstant(signedZero(negative), plan)
	}
	if plan.TargetType.Kind == IntType || plan.TargetType.Kind == UintType {
		if finiteNumericConversionFailure(plan.TargetType, exact) != "" {
			return DefaultConstant{}, compileTimeNotConstant
		}
		integer := new(big.Int).Set(exact.Num())
		return DefaultConstant{Kind: IntType, Lexeme: integer.String(), Integer: integer}, compileTimeEvaluated
	}
	if plan.TargetType.Kind == BoolType {
		return floatConversionConstant(1, plan)
	}
	number, _ := exact.Float64()
	return floatConversionConstant(number, plan)
}
