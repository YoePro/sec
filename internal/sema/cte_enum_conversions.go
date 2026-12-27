package sema

import (
	"math/big"

	"sec/internal/ast"
)

// enumUnderlying returns the underlying integer or string value of an enum
// constant that conversion expr turns into its underlying representation.
// Rules: rules/declarations/enums.md — § 12.1;
// rules/compiler/compile_time_evaluation.md — § 24.
func (x *cteExecutor) enumUnderlying(expr ast.Expression, value DefaultConstant) (DefaultConstant, bool) {
	call, isCall := expr.(*ast.CallExpression)
	if !isCall || value.Kind != EnumType {
		return DefaultConstant{}, false
	}
	fact, recorded := x.a.ResolvedEnumConversionOf(call)
	if !recorded || fact.Kind != ResolvedEnumToInteger && fact.Kind != ResolvedEnumToString {
		return DefaultConstant{}, false
	}
	declared, known := fact.EnumType.EnumConsts[value.Nominal.Member]
	switch {
	case !known:
		return DefaultConstant{}, false
	case declared.StringValue != nil:
		return DefaultConstant{Kind: StringType, String: *declared.StringValue, Lexeme: value.Lexeme}, true
	case declared.Value != nil:
		return DefaultConstant{Kind: fact.IntegerType.Kind, Integer: new(big.Int).Set(declared.Value), Lexeme: declared.Value.String()}, true
	}
	return DefaultConstant{}, false
}
