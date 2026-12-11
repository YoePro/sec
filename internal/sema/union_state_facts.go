package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// ResolvedUnionState is the union state Sema established at one source use
// of a local union, Option or Result binding: whether the binding may still
// hold the compiler-known empty initialization state (only an `is empty`
// test or a match subject may inspect it then), and the active variant
// soundly proven at this point with its provenance. It snapshots the facts
// the state tests, match planning and the read check consumed; nothing is
// derived again by tooling.
//
// Rules:
//   - rules/declarations/unions.md — §7.1 "Purpose", §8.1 "Active variant test", §8.3 "Data-flow refinement"
//   - rules/control-flow/flowcontrol_match.md — § 5 "Reachable-state exhaustiveness (MD-042)"
//   - rules/tooling/lsp.md — "Hover"
type ResolvedUnionState struct {
	Binding string
	Type    Type
	// MayBeEmpty marks a binding declared without a union value that is not
	// definitely assigned on every path reaching this use.
	MayBeEmpty bool
	// Declaration is the binding's declaration token.
	Declaration lexer.Token
	// Active is the proven active variant; nil when none is proven here.
	Active *ResolvedVariantProof
}

// recordUnionStateUse snapshots the union state of a binding at one use.
// Rules: rules/declarations/unions.md — §§ 7.1, 8.1, 8.3.
func (a *Analyzer) recordUnionStateUse(binding string, token lexer.Token, mayBeEmpty bool) {
	if a == nil || token.Line == 0 || binding == "" {
		return
	}
	symbol, ok := a.symbols.lookup(binding)
	if !ok || len(provableMatchVariants(symbol.Type)) == 0 {
		return
	}
	state := ResolvedUnionState{Binding: binding, Type: symbol.Type, MayBeEmpty: mayBeEmpty, Declaration: symbol.Token}
	if !mayBeEmpty {
		state.Active = a.provenMatchVariant(&ast.Identifier{Token: token, Value: binding}, symbol.Type, "")
	}
	if a.unionStateUses == nil {
		a.unionStateUses = map[sourceTokenKey]ResolvedUnionState{}
	}
	a.unionStateUses[sourceTokenLocation(token)] = state
}

// ResolvedUnionStateAt returns the union state fact recorded at one source
// position, detached.
// Rules: rules/declarations/unions.md — §§ 7.1, 8.1; rules/tooling/lsp.md — "Hover".
func (a *Analyzer) ResolvedUnionStateAt(file string, line, column int) (ResolvedUnionState, bool) {
	if a == nil {
		return ResolvedUnionState{}, false
	}
	state, ok := a.unionStateUses[sourceTokenKey{File: file, Line: line, Column: column}]
	if !ok {
		return ResolvedUnionState{}, false
	}
	if state.Active != nil {
		active := *state.Active
		state.Active = &active
	}
	return state, true
}
