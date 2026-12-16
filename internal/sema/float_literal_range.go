package sema

import (
	"fmt"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/sema/constant"
)

// validateResolvedFloatLiterals checks exact source spelling at the final
// contextual binary width, after overload selection and operator shaping.
// Checking during initial inference would wrongly reject a g literal first
// inferred as platform float32 and subsequently shaped to explicit float64.
// Decimal sources of runtime conversions keep their decimal type and are
// deliberately excluded. Sorting gives diagnostics stable source order.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§11–19;
// rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §3(7).
func (a *Analyzer) validateResolvedFloatLiterals() {
	literals := make([]ast.Expression, 0)
	for expr, typ := range a.expressionTypes {
		if typ.Kind != FloatType {
			continue
		}
		switch expr.(type) {
		case *ast.IntegerLiteral, *ast.FloatLiteral:
			literals = append(literals, expr)
		}
	}
	sortExpressionsBySource(literals)
	for _, literal := range literals {
		typ := a.expressionTypes[literal]
		if _, err := constant.FloatLiteralBits(literal.TokenLiteral(), uint16(typ.FloatBits)); err != nil {
			a.addErrorAtTokenWithMetadata(expressionToken(literal), diagnostics.FloatLiteralOutOfRange,
				"Use a representable literal or a wider numeric type. Decimal literals retain their exact spelling without a binary floating-point conversion.",
				"floating literal %s exceeds the finite range of %s (binary%d)", literal.TokenLiteral(), typeDisplayName(typ), typ.FloatBits)
		}
	}
}

// validateResolvedDecimalLiterals checks every literal whose final type is
// decimal or decimal128, also one without a declared target (`let a :=
// 1e-2147483648m`): its exact spelled value needs a legal representation,
// an int32 scale and a coefficient of the type's width (MD-066 § 3(7)). The
// check is bounded for any spelling (constant.DecimalLiteral,
// constant.FitDecimal). A literal whose target mismatch was already
// reported keeps that one diagnostic.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 7–8;
// rules/types/types.md — "Decimal scale".
func (a *Analyzer) validateResolvedDecimalLiterals() {
	literals := make([]ast.Expression, 0)
	negated := map[ast.Expression]bool{}
	for expr, typ := range a.expressionTypes {
		if typ.Kind != DecimalType {
			continue
		}
		switch expr := expr.(type) {
		case *ast.IntegerLiteral, *ast.FloatLiteral:
			literals = append(literals, expr)
		case *ast.PrefixExpression:
			// `-9223372036854775808m` is checked as the negated value.
			if expr.Operator == "-" && isNumericLiteral(expr.Right) {
				literals = append(literals, expr)
				negated[expr.Right] = true
			}
		}
	}
	sortExpressionsBySource(literals)
	reported := map[[3]any]bool{}
	for _, err := range a.errors {
		reported[[3]any{err.File, err.Line, err.Column}] = true
	}
	for _, literal := range literals {
		typ := a.expressionTypes[literal]
		token := expressionToken(literal)
		if negated[literal] || reported[[3]any{token.File, token.Line, token.Column}] {
			continue
		}
		if value, ok := decimalLiteralValue(literal); ok && value.fitsCoefficientBits(decimalCoefficientBits(typ)) {
			continue
		}
		bits := decimalCoefficientBits(typ)
		a.addErrorAtTokenWithMetadata(token, "",
			fmt.Sprintf("a %s literal needs an exact value with a signed %d-bit coefficient and an int32 scale; only exact trailing zeros may move to a coarser scale, so write fewer significant digits or use decimal128", typeDisplayName(typ), bits),
			"decimal literal %s has no exact %s representation", literal.String(), typeDisplayName(typ))
	}
}

// sortExpressionsBySource orders expressions by file, line and column so
// diagnostics come in stable source order.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — § 8 (deterministic diagnostics).
func sortExpressionsBySource(expressions []ast.Expression) {
	sort.Slice(expressions, func(i, j int) bool {
		left, right := expressionToken(expressions[i]), expressionToken(expressions[j])
		if left.File != right.File {
			return left.File < right.File
		}
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		return left.Column < right.Column
	})
}
