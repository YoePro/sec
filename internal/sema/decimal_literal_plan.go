package sema

import (
	"math/big"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema/constant"
)

// DecimalRepresentationPlan is the representation of one decimal type
// (P21 §§ 25–27): its carrier kind, the signed coefficient width and the
// signed int32 scale width the semantic domain uses, and the selected layout
// reference of its carrier ({i64,i32} or {i128,i32}) under the active plan.
// Layout is present only when a plan resolved it; the coefficient and scale
// domain never depend on it.
type DecimalRepresentationPlan struct {
	Type            Type
	Kind            string
	CoefficientBits int
	ScaleBits       int
	// LayoutRequirement is the resolver requirement identity; Layout is
	// the resolved record when the analyzer has a plan.
	LayoutRequirement string
	Layout            *ResolvedLayoutFact
}

// ResolvedDecimalLiteralPlan is the immutable plan of one decimal literal
// (P21 §§ 7–8, 26–27): the source spelling and its radix, exponent and sign,
// the exact value the spelling denotes (ExactCoefficient × 10^-SpellingScale,
// SpellingScale within the ±(2^40+1) bound of constant.DecimalLiteral), the legal
// representation selected for the target (Coefficient × 10^-Scale, the
// int32 scale closest to the spelling's), the target type, its
// representation plan and the source location. Consumers read it instead of
// reparsing the token.
type ResolvedDecimalLiteralPlan struct {
	Lexeme           string
	Radix            int
	Exponent         int64
	Negative         bool
	ExactCoefficient *big.Int
	SpellingScale    int64
	Coefficient      *big.Int
	Scale            int32
	Target           Type
	Representation   DecimalRepresentationPlan
	Location         lexer.Token
}

// ResolvedDecimalLiteralPlanOf publishes the plan of a decimal-typed literal
// expression: an integer or decimal-form literal, optionally under unary
// signs. It reports false for a non-literal, a literal not resolved to a
// decimal type, or a spelling with no exact representation in that type.
// Every big integer is a fresh copy.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 7–8, 25–27;
// rules/types/types.md — "Decimal scale" (MD-066 § 3(7)).
func (a *Analyzer) ResolvedDecimalLiteralPlanOf(expr ast.Expression) (ResolvedDecimalLiteralPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedDecimalLiteralPlan{}, false
	}
	target, ok := a.ResolvedTypeOf(expr)
	if !ok {
		return ResolvedDecimalLiteralPlan{}, false
	}
	return a.DecimalLiteralPlanFor(expr, target)
}

// DecimalLiteralPlanFor publishes the plan of a literal expression shaped by
// its context to the decimal target type (an unsuffixed `2` initializing a
// named fixed-scale decimal field keeps its integer resolved type while its
// context selects the decimal; operators.md § 17(7)). The target must be
// decimal or a named type over one.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 7–8, 26–27.
func (a *Analyzer) DecimalLiteralPlanFor(expr ast.Expression, target Type) (ResolvedDecimalLiteralPlan, bool) {
	if a == nil || expr == nil || !decimalTarget(target) {
		return ResolvedDecimalLiteralPlan{}, false
	}
	negative := false
	literal := expr
	for {
		prefix, isPrefix := literal.(*ast.PrefixExpression)
		if !isPrefix {
			break
		}
		if prefix.Operator != "-" && prefix.Operator != "+" {
			return ResolvedDecimalLiteralPlan{}, false
		}
		negative = negative != (prefix.Operator == "-")
		literal = prefix.Right
	}
	var token lexer.Token
	switch node := literal.(type) {
	case *ast.IntegerLiteral:
		token = node.Token
	case *ast.FloatLiteral:
		token = node.Token
	default:
		return ResolvedDecimalLiteralPlan{}, false
	}
	plan := ResolvedDecimalLiteralPlan{Lexeme: token.Lexeme, Radix: 10, Negative: negative, Target: target,
		Representation: a.DecimalRepresentationPlanOf(target), Location: token}
	digits, suffix := ast.SplitNumericLiteralSuffix(token.Lexeme)
	if suffix == "t" || suffix == "r" {
		return ResolvedDecimalLiteralPlan{}, false
	}
	if integer, isInteger := ast.ParseIntegerFormNumericLiteralLexeme(token.Lexeme); isInteger {
		plan.ExactCoefficient, plan.Radix = integer, literalRadix(digits)
	} else {
		normalized := ast.NormalizeNumericLiteralLexeme(digits)
		coefficient, scale, parsed := constant.DecimalLiteral(normalized)
		if !parsed {
			return ResolvedDecimalLiteralPlan{}, false
		}
		plan.ExactCoefficient, plan.SpellingScale = coefficient, scale
		if index := strings.IndexAny(normalized, "eE"); index >= 0 {
			_, fraction, _ := strings.Cut(normalized[:index], ".")
			plan.Exponent = int64(len(fraction)) - scale
		}
	}
	if negative {
		plan.ExactCoefficient.Neg(plan.ExactCoefficient)
	}
	coefficient, scale, fits := constant.FitDecimal(plan.ExactCoefficient, plan.SpellingScale, plan.Representation.CoefficientBits)
	if !fits {
		return ResolvedDecimalLiteralPlan{}, false
	}
	plan.Coefficient, plan.Scale = coefficient, scale
	plan.ExactCoefficient = new(big.Int).Set(plan.ExactCoefficient)
	return plan, true
}

// DecimalRepresentationPlanOf describes the representation of a decimal
// type: decimal has a signed 64-bit coefficient, decimal128 a signed
// 128-bit one, both a signed int32 scale (layout.md § 19; MD-066 § 2), plus
// the plan-resolved carrier layout when the analyzer has a plan.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 25–26;
// rules/memory/layout.md — § 19.
func (a *Analyzer) DecimalRepresentationPlanOf(typ Type) DecimalRepresentationPlan {
	bits := int(decimalCoefficientBits(typ))
	plan := DecimalRepresentationPlan{Type: typ, Kind: "decimal", CoefficientBits: bits, ScaleBits: 32}
	if bits == 128 {
		plan.Kind = "decimal128"
	}
	if a == nil {
		return plan
	}
	plan.LayoutRequirement = a.LayoutRequirementOf(typ).TypeIdentity
	if fact, ok := a.ResolvedLayoutFactOf(typ); ok {
		plan.Layout = &fact
	}
	return plan
}

// literalRadix is the radix of an integer-form literal spelling.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — § 7.
func literalRadix(digits string) int {
	if len(digits) > 2 && digits[0] == '0' {
		switch digits[1] {
		case 'b', 'B':
			return 2
		case 'o', 'O':
			return 8
		case 'x', 'X':
			return 16
		}
	}
	return 10
}

// decimalTarget reports whether typ is decimal or a named type over one.
// Rules: rules/types/types.md — "Decimal scale".
func decimalTarget(typ Type) bool {
	for depth := 0; depth < 64; depth++ {
		if typ.Kind == DecimalType {
			return true
		}
		if typ.NamedBase == nil {
			return false
		}
		typ = *typ.NamedBase
	}
	return false
}
