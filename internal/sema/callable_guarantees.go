package sema

import (
	"math/big"

	"sec/internal/lexer"
)

// CallableGuaranteeClassification distinguishes source obligations from
// abstract requirements and untrusted foreign claims. None is a verified fact
// or an authorized assumption consumable by StackCallableContractStore.
// Rules: rules/foundations/attributes.md — §98(2-3).
type CallableGuaranteeClassification string

const (
	CallableGuaranteeObligation  CallableGuaranteeClassification = "implementation-obligation"
	CallableGuaranteeRequirement CallableGuaranteeClassification = "abstract-requirement"
	CallableGuaranteeUntrusted   CallableGuaranteeClassification = "untrusted-foreign-claim"
)

// DeclaredStackGuarantee retains an exact canonical decimal byte count. Present
// distinguishes a finite zero-byte guarantee from absence. Strings and tokens
// make declaration snapshots value-owned, with no mutable big.Int alias.
// Rules: rules/foundations/attributes.md — §96(3-6).
type DeclaredStackGuarantee struct {
	Present bool
	Bytes   string
	Source  lexer.Token
}

// DeclaredCallableGuarantees is normalized declaration metadata, not proof.
// Fixed measurement slots give an order-independent set. NoReentry never
// fabricates a bound. CompilationPlan stays unknown until graph qualification.
// Authorization/proof producers own any promotion to trusted/verified evidence;
// this producer cannot populate those evidence stores from annotations.
// Rules: rules/analysis/call_graph.md — §47(5), §80(6-9);
// rules/foundations/attributes.md — §§96-98.
type DeclaredCallableGuarantees struct {
	Machine, Semantic DeclaredStackGuarantee
	NoReentry         bool
	NoReentrySource   lexer.Token
	Classification    CallableGuaranteeClassification
	Declaration       lexer.Token
	CompilationPlan   string
}

// empty tests semantic absence rather than interpreting zero bytes as absent.
// Rules: rules/foundations/attributes.md — §96(4), §97(2).
func (g DeclaredCallableGuarantees) empty() bool {
	return !g.Machine.Present && !g.Semantic.Present && !g.NoReentry
}

// identityKey contains invocation requirements only. Source positions, proof
// classification and plan qualification are provenance, not overload or type
// discriminators. Canonical decimal text preserves arbitrary-width byte counts.
// Rules: rules/foundations/attributes.md — §96(6); rules/analysis/call_graph.md — §47(5).
func (g DeclaredCallableGuarantees) identityKey() any {
	return [5]any{g.Machine.Present, g.Machine.Bytes, g.Semantic.Present, g.Semantic.Bytes, g.NoReentry}
}

// valid validates claim metadata without accepting it as a proof. A plan-bound
// graph may not reuse claims from an unqualified or different plan snapshot.
// Rules: rules/foundations/attributes.md — §98(2-3);
// rules/analysis/call_graph.md — §47(5).
func (g DeclaredCallableGuarantees) valid(scope CallGraphScope) bool {
	if g.empty() {
		return g == (DeclaredCallableGuarantees{})
	}
	if g.CompilationPlan != scope.CompilationPlan || g.Declaration.Line <= 0 {
		return false
	}
	switch g.Classification {
	case CallableGuaranteeObligation, CallableGuaranteeRequirement, CallableGuaranteeUntrusted:
	default:
		return false
	}
	for _, bound := range []DeclaredStackGuarantee{g.Machine, g.Semantic} {
		if !bound.Present {
			if bound != (DeclaredStackGuarantee{}) {
				return false
			}
			continue
		}
		n, ok := new(big.Int).SetString(bound.Bytes, 10)
		if !ok || n.Sign() < 0 || n.String() != bound.Bytes || bound.Source.Line <= 0 {
			return false
		}
	}
	if g.NoReentry {
		return g.NoReentrySource.Line > 0
	}
	return g.NoReentrySource == (lexer.Token{})
}

// CallableContractOf exposes a resolved function/specialization's canonical
// invocation contract with its normalized claims. Declaration identity and
// signature/overload resolution stay with their existing owners.
// Rules: rules/analysis/call_graph.md — §§47,49; rules/foundations/attributes.md — §96(6), §98.
func CallableContractOf(function Function) *OpenCallableContract {
	contract := functionTypeGraphContract(functionTypeFromFunction(function))
	if contract == nil {
		return nil
	}
	// This is declaration metadata, not a conversion to an anonymous Sec
	// callable. In particular retain the foreign ABI and unsafe boundary.
	contract.Provenance = "validated-callable-declaration"
	contract.Operation = function.Module + "::" + function.Name
	contract.Unsafe = function.Unsafe
	if function.Extern {
		contract.ABI = function.ABI
	}
	if function.ImplTarget != "" && !function.Static {
		contract.Receiver = function.Module + "::" + function.ImplTarget
		contract.ReceiverMutable = function.ReceiverMutable
	}
	contract.setIdentity()
	return contract
}
