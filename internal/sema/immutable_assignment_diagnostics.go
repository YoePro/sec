package sema

import (
	"fmt"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportImmutablePlaceAssignment reports a write through a field, element or
// dereference path whose root grants no write authority. Fields carry no
// independent mutability; the authority comes from the root binding, a
// `ref mut` borrow or parameter, or the inferred mutating receiver of a method.
// Rules: rules/memory/ownership.md — § 8 "Field mutability and receiver authority";
// rules/tooling/diagnostics.md — § 12 "Diagnostic registry".
func (a *Analyzer) reportImmutablePlaceAssignment(token lexer.Token, place Place) {
	help := fmt.Sprintf("A write needs authority from the root of its path: declare %s with `let mut`, or take it as a `ref mut` parameter or borrow.", place.Root)
	a.addErrorAtTokenWithMetadata(token, diagnostics.ImmutablePlaceAssignment, help, "cannot assign to immutable place %s", place.String())
}

// reportImmutableVariableAssignment reports assignment to an immutable binding.
// Rules: rules/memory/ownership.md — § 8; rules/tooling/diagnostics.md — § 12.
func (a *Analyzer) reportImmutableVariableAssignment(token lexer.Token, name string) {
	help := fmt.Sprintf("Declare %s with `let mut` to assign it again, or introduce a new binding.", name)
	a.addErrorAtTokenWithMetadata(token, diagnostics.ImmutableVariableAssignment, help, "cannot assign to immutable variable %s", name)
}
