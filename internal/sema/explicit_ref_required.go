package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// explicitRefRequiredHelp is the canonical S1169 help text (MD-080).
const explicitRefRequiredHelp = "Only call arguments may borrow implicitly.\nWrite `ref value` or `ref mut value` to create an explicit reference."

// rejectImplicitBorrow reports an owned value used where a direct reference
// is required outside a call argument. Marker-free borrowing exists only at
// call sites (borrowing.md § 15.2); every other reference creation needs an
// explicit `ref` / `ref mut` (references.md § 5). Accepting the owned value
// would create a reference without a recorded origin, so a borrow of local
// storage stored through a `ref mut` parameter or returned from the function
// would escape unchecked and dangle. A bare range `values[..]` is such a value
// for `ref T[]`; every other slice conversion has its own rules.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 5.1, 15.2
//   - rules/memory/references.md — § 5
//   - rules/collections/collections.md — § 7.3
//   - rules/tooling/diagnostics.md — S1169 borrowing.explicit-ref-required (MD-080)
func (a *Analyzer) rejectImplicitBorrow(target, value Type, expr ast.Expression) bool {
	if expr == nil || target.Kind != ReferenceType || target.Element == nil {
		return false
	}
	// A range of an array or slice names a borrow it does not create: only an
	// explicit ref records the origin that keeps the source in place.
	if target.Element.Kind == SliceType && value.Kind != SliceType {
		return false
	}
	switch value.Kind {
	case ReferenceType, InvalidType, NeverType, AnyType:
		return false
	}
	if !canInitialize(*target.Element, value, expr) {
		return false
	}
	marker := "ref"
	if target.ReferenceMutable {
		marker = "ref mut"
	}
	// The help is the canonical S1169 text (MD-080); the message names the
	// required reference type, the source Place and ref versus ref mut.
	given := "owned " + typeDisplayName(value)
	if value.Kind == SliceType {
		given = "a range without a borrow"
	}
	remedy := "write `" + marker + " " + expr.String() + "`"
	switch expr.(type) {
	case *ast.Identifier, *ast.MemberExpression, *ast.IndexExpression, *ast.SliceExpression:
	default:
		remedy = "borrow the value where it is named with `" + marker + "`"
	}
	a.addErrorAtTokenWithMetadata(expressionToken(expr), diagnostics.BorrowExplicitRefRequired,
		explicitRefRequiredHelp,
		"%s is required here, got %s; %s", typeDisplayName(target), given, remedy)
	return true
}
