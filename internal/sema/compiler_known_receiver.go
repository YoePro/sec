package sema

import "sec/internal/ast"

// compilerKnownReceiverType queries the current binding or an already inferred
// receiver expression. Projection/property/call receivers must never be
// inferred here: lookup and select readiness cannot evaluate user code again.
// Rules: rules/compiler/compiler_known_members.md — Lookup order;
// rules/concurrency/select.md — §§7,42;
// rules/declarations/functions.md — Receiver evaluation.
func (a *Analyzer) compilerKnownReceiverType(expr ast.Expression) (Type, bool) {
	if identifier, ok := expr.(*ast.Identifier); ok {
		symbol, found := a.symbols.lookup(identifier.Value)
		if found {
			return symbol.Type, true
		}
		return Type{}, false
	}
	return a.ResolvedTypeOf(expr)
}
