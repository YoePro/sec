package sema

import "sec/internal/lexer"

// ResolvedContractOrigin identifies the declaration that owns one effective
// condition, independently of its position in the flattened check sequence.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9,12;
// rules/types/contracts.md — §13.1.
type ResolvedContractOrigin struct {
	TypeIdentity     string
	DeclarationIndex int
	Source           lexer.Token
}

// ResolvedContractOriginOf reads canonical nominal ancestry and retained source
// tokens; it neither evaluates contracts nor performs overload resolution.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9,12;
// rules/types/contracts.md — §13.1.
func ResolvedContractOriginOf(typ Type, effective int) (ResolvedContractOrigin, bool) {
	if effective < 0 || effective >= len(typ.Contracts) {
		return ResolvedContractOrigin{}, false
	}
	for typ.NamedBase != nil && effective < len(typ.NamedBase.Contracts) {
		typ = *typ.NamedBase
	}
	local := effective
	if typ.NamedBase != nil {
		local -= len(typ.NamedBase.Contracts)
	}
	return ResolvedContractOrigin{TypeIdentity: canonicalTypeIdentity(typ), DeclarationIndex: local, Source: contractSource(typ.Contracts[effective])}, true
}

// resolvedContractPredicate keeps public local ordinals separate from proof
// sequence positions for every represented named conversion/getter family.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§10,12,17.
func resolvedContractPredicate(typ Type, index int) ResolvedContractPredicate {
	predicate := ResolvedContractPredicate{DeclarationIndex: index, EffectiveIndex: index}
	if origin, ok := ResolvedContractOriginOf(typ, index); ok {
		predicate.DeclarationIndex = origin.DeclarationIndex
		predicate.Origin = &origin
	}
	return predicate
}
