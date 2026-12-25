package sema

import "strings"

// TypeSummary is the canonical ToString text of a value whose type has no
// text of its own: the full source name of its type, with the declaring module
// of every user type, such as `main.Box[int]` or `main.Point[3]`. Core and
// builtin types are written unqualified, as source writes them.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — §§ 52.1(3), 59(6), 61A
func TypeSummary(typ Type) string { return typeDisplayName(qualifiedForSummary(typ, 0)) }

// qualifiedForSummary names every user type inside typ by its module.
// Rules: rules/compiler/compiler_known_members.md — § 61A;
// rules/projects/modules.md — §§ 7–9.
func qualifiedForSummary(typ Type, depth int) Type {
	if depth > maxTypeSummaryDepth {
		return typ
	}
	if typ.Name != "" && typ.Module != "" && typ.Module != "core" && (typ.Named || typ.Declared) && !strings.HasPrefix(typ.Name, typ.Module+".") {
		typ.Name = typ.Module + "." + typ.Name
	}
	typ.TypeArgs = qualifiedListForSummary(typ.TypeArgs, depth)
	typ.FunctionParameterTypes = qualifiedListForSummary(typ.FunctionParameterTypes, depth)
	if typ.Element != nil {
		element := qualifiedForSummary(*typ.Element, depth+1)
		typ.Element = &element
	}
	if typ.FunctionReturnType != nil {
		result := qualifiedForSummary(*typ.FunctionReturnType, depth+1)
		typ.FunctionReturnType = &result
	}
	return typ
}

// maxTypeSummaryDepth bounds a type that reaches itself through its arguments.
const maxTypeSummaryDepth = 64

// qualifiedListForSummary qualifies ordered component types.
// Rules: rules/compiler/compiler_known_members.md — § 61A.
func qualifiedListForSummary(types []Type, depth int) []Type {
	if len(types) == 0 {
		return types
	}
	qualified := make([]Type, len(types))
	for index, typ := range types {
		qualified[index] = qualifiedForSummary(typ, depth+1)
	}
	return qualified
}
