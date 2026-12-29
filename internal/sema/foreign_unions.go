package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// ForeignUnionAccess reports a member access that reads or writes one member
// of a C union: the program, not the compiler, knows which member was stored.
// Rules: rules/platform/ffi.md — § 18.
func (plan ResolvedStructMemberPlan) ForeignUnionAccess() bool {
	return plan.Kind == MemberStoredField && plan.OwnerType.ForeignUnion
}

// overlappingReceiver reports whether the members of object share one storage.
// Rules: rules/platform/ffi.md — § 18.
func (a *Analyzer) overlappingReceiver(object ast.Expression) bool {
	typ, known := a.ResolvedTypeOf(object)
	return known && dereferenceType(typ).ForeignUnion
}

// checkForeignUnionLiteral requires exactly one member in a C union literal.
// Members share one storage, so a second one would replace the first, and none
// would leave the value without content. A spread copies every member.
// Rules: rules/platform/ffi.md — § 18.
func (a *Analyzer) checkForeignUnionLiteral(typ Type, expr *ast.StructLiteral) bool {
	const help = "Write one member, or assign the whole union to copy it."
	members := 0
	for _, field := range expr.Fields {
		if field.Spread {
			a.addErrorAtTokenWithMetadata(field.Token, diagnostics.ForeignUnionConstruction, help,
				"a C union cannot be built with a spread; the members of %s share one storage", typeDisplayName(typ))
			return false
		}
		if members++; members == 2 {
			a.addErrorAtTokenWithMetadata(field.Name.Token, diagnostics.ForeignUnionConstruction, help,
				"C union %s is given more than one member; its members share one storage", typeDisplayName(typ))
			return false
		}
	}
	if members == 0 {
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.ForeignUnionConstruction, "Write the one member the value starts with.",
			"C union %s must be given one member; it has no starting value", typeDisplayName(typ))
		return false
	}
	return true
}
