package sema

import (
	"strconv"

	"sec/internal/ast"
)

// NumericUnitConstantOf exposes the resolved numeric associated Unit property
// as ordinary Option data. The type's retained unit spelling is the shared
// unit-expression rendering; it is never replaced by a base unit or Symbol.
// Instance/user properties cannot acquire this compiler-known behavior.
// Rules: rules/library/core-library.md — §9.4(7);
// rules/corrections/applied/md150-float-core-members-correction-20261125-20261128.md — §8(1–6).
func (a *Analyzer) NumericUnitConstantOf(expr *ast.MemberExpression) (DefaultConstant, bool) {
	if a == nil || expr == nil || expr.Property == nil {
		return DefaultConstant{}, false
	}
	member, ok := a.CompilerKnownMemberAt(expr.Property.Token.File, expr.Property.Token.Line, expr.Property.Token.Column)
	if !ok || member.ID != "CKM-NUMERIC-UNIT" {
		return DefaultConstant{}, false
	}
	owner, ok := a.numericUnitOwners[expr]
	if !ok {
		return DefaultConstant{}, false
	}
	if owner.Unit == "" {
		return variantValue(member.Result, "None", nil), true
	}
	payload := DefaultConstant{Kind: StringType, String: owner.Unit, Lexeme: strconv.Quote(owner.Unit)}
	return variantValue(member.Result, "Some", &payload), true
}
