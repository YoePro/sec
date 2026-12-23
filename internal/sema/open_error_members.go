package sema

import "sort"

// OpenErrorType is the closed representation of the open root `error`: one
// variant for every concrete error type the analyzed program declares, each
// carrying that type unchanged. The set is the one the open-error discard rule
// uses. A type that stores an `error` itself is left out, since it would
// contain its own representation; widening it stays a named boundary.
// Rules: rules/errors/errorhandling.md — §§ 2.1, 4.1 (identity and payload are
// kept; the representation is the compiler's).
func (a *Analyzer) OpenErrorType() Type {
	root := Type{Name: "error", Kind: UnionType, Intrinsic: true, ErrorAssignable: true}
	members := map[string]Type{}
	for _, typ := range a.types {
		if !typ.ErrorAssignable || typ.Kind != EnumType && typ.Kind != UnionType && typ.Kind != StructType ||
			len(typ.GenericParameters) != 0 || typeMentionsErrorRoot(typ, map[string]bool{}) {
			continue
		}
		members[canonicalTypeIdentity(typ)] = typ
	}
	names := make([]string, 0, len(members))
	for name := range members {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		payload := members[name]
		root.UnionVariants = append(root.UnionVariants, UnionVariant{Name: name, Payload: &payload})
	}
	return root
}
