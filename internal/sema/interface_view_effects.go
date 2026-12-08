package sema

import "sec/internal/lexer"

// recordInterfaceInvocationEffects contributes the unknown invocation effects that
// the selected interface requirement does not exclude. Only declared guarantees
// are usable here; known implementations never strengthen the abstract promise.
// Argument evaluation and caller cleanup have their own graph sites and are not
// removed. Conformance proof independently verifies every declared guarantee.
// Borrowed views and generic constraints share this declared-contract policy;
// serialized contract/proof transport retains its separate owner.
// Rules: rules/declarations/interfaces.md — §7 Amendment MD-053, §7.1;
// rules/compiler/monomorphization.md — §§5.4,12.5;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — §5(1–3), §6(6).
func (a *Analyzer) recordInterfaceInvocationEffects(caller CallableID, declared []DeclaredEffectGuarantee, source lexer.Token) {
	var noAlloc, noPanic, noBlock bool
	for _, effect := range declared {
		switch effect.Guarantee {
		case GuaranteeNoAlloc:
			noAlloc = true
		case GuaranteeNoPanic:
			noPanic = true
		case GuaranteeNoBlock:
			noBlock = true
		}
	}
	if !noPanic {
		a.callGraph.addEffect(caller, EffectSite{Kind: EffectMayPanicUnknownCallee, Source: source})
	}
	if !noAlloc {
		a.callGraph.addArenaEffect(caller, ArenaEffectSite{Kind: ArenaEffectUnknownCallee, Source: source, UnknownAllocation: true, OpenDispatch: true})
	}
	if !noBlock {
		a.callGraph.addBlockEffect(caller, BlockEffectSite{Kind: BlockEffectUnknownCallee, Source: source})
	}
}
