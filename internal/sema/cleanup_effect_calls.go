package sema

import "sort"

// linkOwnedCleanupEffects includes custom free calls from canonical ownership
// registrations in the invocation's effect graph. Registration is a may-cleanup
// obligation, not a claim that every exit executes that destructor: precise
// cancellation/active-payload schedules remain owned by cleanup CFG lowering.
// Defer bodies already have their own graph edges. Remaining field cleanup
// after a custom free is linked by linkGeneratedFieldCleanup.
// Rules: rules/memory/destruction.md — §§6.1,7,9,15.4–15.5;
// rules/foundations/attributes.md — @noAlloc, @noPanic, @noBlock verification;
// rules/declarations/interfaces.md — §7 Amendment MD-053.
func (a *Analyzer) linkOwnedCleanupEffects() {
	freeByPlan := a.cleanupFreeFunctions()
	invocations := make([]CallableID, 0, len(a.cleanupFlow.roots))
	for invocation := range a.cleanupFlow.roots {
		invocations = append(invocations, invocation)
	}
	sort.Slice(invocations, func(i, j int) bool { return invocations[i] < invocations[j] })
	for _, invocation := range invocations {
		plan, ok := a.resolvedCleanupPlanOfInvocation(invocation)
		if !ok {
			continue
		}
		for _, registration := range plan.Registrations {
			if registration.Kind != CleanupRegisterDefer && !a.ownerNeverLeft(registration) {
				a.linkOwnedCleanupRegistrationEffects(invocation, registration, freeByPlan)
			}
		}
		for _, site := range a.destroyedValueSites(invocation) {
			a.linkOwnedCleanupRegistrationEffects(invocation, site, freeByPlan)
		}
	}
}

// cleanupFreeFunctions maps canonical destruction identities to the validated
// custom-free bodies represented by this analysis snapshot.
// Rules: rules/memory/destruction.md — §§7.2,15.4–15.5.
func (a *Analyzer) cleanupFreeFunctions() map[DestructionPlanID]Function {
	freeByPlan := map[DestructionPlanID]Function{}
	for name := range a.customFreeDeclarations {
		if typ, ok := a.types[name]; ok {
			if free, ok := a.customFreeFunction(name); ok {
				freeByPlan[destructionPlanIDOf(typ)] = free
			}
		}
	}
	return freeByPlan
}

// linkSpecializedCleanupEffects replaces template ownership-effect sites with
// destruction plans resolved for this concrete substitution. The returned sites
// must not also copy their template unknown effects/generated cleanup edges.
// This refines inferred specialization facts without weakening template proof.
// Rules: rules/compiler/monomorphization.md — §§5.4,12.5;
// rules/memory/destruction.md — §§6.1,7,9.2.
func (a *Analyzer) linkSpecializedCleanupEffects(template, specialization CallableID, substitution map[string]Type) map[sourceTokenKey]bool {
	sites := map[sourceTokenKey]bool{}
	plan, ok := a.resolvedCleanupPlanOfInvocation(template)
	if !ok {
		return sites
	}
	freeByPlan := a.cleanupFreeFunctions()
	for _, registration := range append(plan.Registrations, a.destroyedValueSites(template)...) {
		if registration.Kind == CleanupRegisterDefer || a.ownerNeverLeft(registration) {
			continue
		}
		sites[sourceTokenLocation(registration.Source)] = true
		registration.Place.Type = substituteGenericType(registration.Place.Type, substitution)
		registration.Destruction = ResolveDestructionPlans(registration.Place.Type)
		a.linkOwnedCleanupRegistrationEffects(specialization, registration, freeByPlan)
	}
	return sites
}

// linkOwnedCleanupRegistrationEffects follows only owned destruction-plan
// edges, excluding references, phantom type arguments and zero-length arrays.
// Active variants are conservative alternatives. A custom free with no resolved
// body remains unknown; it never becomes a proven effect-free cleanup.
// Unsupported plans (including generic ownership) cannot prove any guarantee.
// Runtime resource release contracts retain their separate owners.
// Rules: rules/memory/destruction.md — §§3,7,15.4–15.5;
// rules/analysis/effect_analysis.md — conservative effect summaries.
func (a *Analyzer) linkOwnedCleanupRegistrationEffects(invocation CallableID, registration ResolvedCleanupRegistrationSite, freeByPlan map[DestructionPlanID]Function) {
	seen := map[DestructionPlanID]bool{}
	var visit func(DestructionPlanID)
	visit = func(id DestructionPlanID) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		plan, ok := registration.Destruction.Plans[id]
		if !ok {
			return
		}
		if plan.Kind == DestructionUnsupported {
			a.recordUnknownCleanupEffects(invocation, registration)
			return
		}
		if plan.CustomFree {
			if free, ok := freeByPlan[id]; ok {
				a.callGraph.addCall(invocation, free, registration.Source, CallDispatchGenerated, CallExecutionSynchronous)
			} else {
				a.recordUnknownCleanupEffects(invocation, registration)
			}
			return
		}
		for _, field := range plan.Fields {
			visit(field.Plan)
		}
		if plan.Kind != DestructionFixedArray || plan.ElementCount != "0" {
			visit(plan.Element)
		}
		for _, part := range plan.Parts {
			visit(part)
		}
		for _, variant := range plan.Variants {
			for _, payload := range variant.Payload {
				visit(payload.Plan)
			}
		}
	}
	visit(registration.Destruction.Root)
}

// recordUnknownCleanupEffects retains the uncertainty of a registered owned
// value whose destruction is not represented by a verified concrete body.
// In particular, one concrete specialization cannot prove arbitrary T cleanup
// effect-free for an explicit template or interface guarantee.
// Rules: rules/compiler/monomorphization.md — §§5.4,12.5;
// rules/declarations/interfaces.md — §6 Amendment MD-053;
// rules/foundations/attributes.md — @noAlloc, @noPanic, @noBlock verification.
func (a *Analyzer) recordUnknownCleanupEffects(invocation CallableID, registration ResolvedCleanupRegistrationSite) {
	a.noteUnknownStaticWrites(invocation, registration.Source, "the cleanup of this value may run any code")
	a.callGraph.addEffect(invocation, EffectSite{Kind: EffectMayPanicUnknownCallee, Source: registration.Source})
	a.callGraph.addArenaEffect(invocation, ArenaEffectSite{Kind: ArenaEffectUnknownCallee, Source: registration.Source, UnknownAllocation: true, OpenDispatch: true})
	a.callGraph.addBlockEffect(invocation, BlockEffectSite{Kind: BlockEffectUnknownCallee, Source: registration.Source})
}
