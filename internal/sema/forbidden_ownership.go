package sema

import (
	"slices"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// rejectForbiddenOwnershipBookkeeping reports every operation that needs
// ownership state at run time in a plan that forbids it. Paths that control
// flow decides are no requirement, so static cleanup on each path stays legal.
// In a template an operation on a value of a type parameter needs state only
// where a demanded specialization destroys something.
// Rules: rules/memory/destruction.md — § 11.2(3)–(6); rules/memory/ownership.md — § 22;
// rules/platform/target_profiles.md — § 41C; rules/compiler/monomorphization.md — §§ 11.2, 12.2–12.3.
func (a *Analyzer) rejectForbiddenOwnershipBookkeeping() {
	policy := a.OwnershipBookkeepingFacts()
	if policy.Policy != layout.OwnershipBookkeepingForbidden {
		return
	}
	var symbolic []RuntimeOwnershipRequirement
	for _, requirement := range a.RuntimeOwnershipRequirements() {
		typ := dereferenceType(requirement.Place.Type)
		pack := typ.Kind == VariadicPackType && typ.Element != nil && typ.Element.Kind == GenericTypePackType
		if requirement.Operation != RuntimeOwnershipTest && (pack || typeMentionsGenericParameter(typ)) {
			symbolic = append(symbolic, requirement)
			continue
		}
		a.reportForbiddenOwnership(requirement, policy)
	}
	if len(symbolic) == 0 {
		return
	}
	templates := map[sourceTokenKey][]int{}
	for _, node := range a.callGraph.Nodes() {
		for index, requirement := range symbolic {
			if node.DeclarationEnd.Line > 0 && withinCallable(sourceTokenLocation(requirement.Source), node) {
				key := sourceTokenLocation(node.Declaration)
				templates[key] = append(templates[key], index)
			}
		}
	}
	reported := map[int]bool{}
	a.walkConcreteGenericRequirements(func(demand concreteGenericRequirement) {
		for _, index := range templates[demand.template] {
			if reported[index] || !destroysInSpecialization(symbolic[index].Place.Type, demand.substitution) {
				continue
			}
			reported[index] = true
			before := len(a.errors)
			a.reportForbiddenOwnership(symbolic[index], policy)
			a.attachInstantiationTrace(before, demand.trace)
		}
	})
}

// destroysInSpecialization reports whether ending a value of the template type
// runs code in a specialization. A type pack ends each of its elements.
// Rules: rules/compiler/monomorphization.md — §§ 11.2, 12.2–12.3.
func destroysInSpecialization(typ Type, substitution map[string]Type) bool {
	typ = dereferenceType(typ)
	if typ.Kind == VariadicPackType && typ.Element != nil && typ.Element.Kind == GenericTypePackType {
		return slices.ContainsFunc(substitution[typ.Element.Name].TypeArgs, func(element Type) bool { return !TriviallyDestructible(element) })
	}
	return !TriviallyDestructible(dereferenceType(substituteGenericType(typ, substitution)))
}

// reportForbiddenOwnership names the Place, where its value ends or begins on
// only some paths, the source of the policy, and how to make the paths agree.
// Rules: rules/memory/destruction.md — § 11.2(6); rules/memory/ownership.md — §§ 22, 34.
func (a *Analyzer) reportForbiddenOwnership(requirement RuntimeOwnershipRequirement, policy layout.OwnershipBookkeepingFacts) {
	place := requirement.Place.String()
	what, help := "", ""
	switch requirement.Operation {
	case RuntimeOwnershipTest:
		what = "testing whether " + place + " is available"
		help = "Do the work of each answer in the branch that decides it, where control flow already knows whether " + place + " holds its value."
	case RuntimeOwnershipDiscard:
		what = "discarding " + place
		help = "Move the discard into the branches that still hold the value, so that every path has ended it before the paths join."
	case RuntimeOwnershipReplacement:
		what = "replacing " + place
		help = "Assign the new value in each branch, or discard " + place + " in the branches that still hold it before the paths join."
	case RuntimeOwnershipScopeExit:
		what = "leaving the scope of " + place
		if requirement.Exit == CleanupExitFallthrough {
			what = "ending the block that owns " + place
		}
		help = "Write discard " + place + " in the branches that still hold it before the paths join, or end the value on every path."
	}
	before := len(a.errors)
	a.addErrorAtTokenWithMetadata(requirement.Source, diagnostics.ForbiddenOwnershipBookkeeping, help,
		"%s needs ownership state at run time, because only some of the paths here still hold its value; %s forbids that state", what, ownershipPolicySource(policy))
	if len(a.errors) == before {
		return
	}
	related := &a.errors[len(a.errors)-1].Related
	for _, end := range a.AvailabilityEndsAffecting(requirement.Place) {
		*related = append(*related, relatedToken(end.Token, end.Place.String()+" stops holding its value on this path"))
	}
	binding := a.bindingIDs[sourceTokenLocation(requirement.Place.RootToken)]
	if _, empty := a.ownedCleanupEmptyDeclarations[binding]; empty && len(*related) == 0 {
		for _, assignment := range a.assignmentsOfOwner(binding) {
			*related = append(*related, relatedToken(assignment, place+" gets a value only on this path"))
		}
	}
}

// ownershipPolicySource names the manifest table or the target constraint that
// set the policy.
// Rules: rules/platform/target_profiles.md — §§ 21, 41C(3).
func ownershipPolicySource(policy layout.OwnershipBookkeepingFacts) string {
	return "ownership_bookkeeping = \"forbidden\" from " + policy.Provenance
}
