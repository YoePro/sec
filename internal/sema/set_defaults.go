package sema

import (
	"math/big"
	"sec/internal/ast"
)

// EmptySetDefault denotes an initialized set with no live elements or backing
// allocation. Bounded capacity remains part of its resolved type; resolving this
// default never asks for an element default or constructs an element.
// Rules: rules/types/default_values.md — §31A(1); collections/collections.md — §15.1A.
const EmptySetDefault DefaultKind = "empty-set"

// isDefaultableEmptySetType recognizes the canonical set carrier, including
// named derivations, independently of element defaultability. Source type
// resolution owns generic arity and positive bounded-capacity validation.
// Rules: rules/types/default_values.md — §§31A, "Named types";
// rules/collections/collections.md — §15.
func isDefaultableEmptySetType(typ Type) bool {
	seen := map[*Type]bool{}
	for typ.NamedBase != nil {
		if seen[typ.NamedBase] {
			return false
		}
		seen[typ.NamedBase] = true
		typ = *typ.NamedBase
	}
	return typ.Kind == StructType && typ.Name == "set" && len(typ.TypeArgs) == 1 && len(typ.ConstArgs) <= 1
}

// checkEmptySetLiteralContracts checks the proven zero length at a constrained
// destination, without claiming length facts for nonempty construction.
// Rules: rules/types/default_values.md — §31A, "Defaults and contracts";
// rules/types/contracts.md — "String and collection contracts".
func (a *Analyzer) checkEmptySetLiteralContracts(typ Type, expr ast.Expression) bool {
	literal, ok := expr.(*ast.SetLiteral)
	if !ok || literal.Invalid || len(literal.Elements) != 0 || !isDefaultableEmptySetType(typ) {
		return false
	}
	return a.checkKnownCollectionLengthContracts(typ, expressionToken(expr), new(big.Int), "set literal")
}
