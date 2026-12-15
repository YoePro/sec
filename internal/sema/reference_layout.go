package sema

import "sec/internal/layout"

// ReferenceLayoutRequirementOf is the layout requirement of one resolved
// safe reference (a creation plan's or a use's facts): its slice or reference
// descriptor carrying the policy that layout.SelectReferencePolicy chose from
// the P15 facts. An
// unselectable reference keeps an empty policy and the returned reason; the
// resolver then reports it unsupported instead of using a RawPtr layout.
// Rules: rules/memory/layout.md — §§ 21(6), 22(2), 22(5)–(6);
// rules/mlir/packages/sec-mlir-dialect_package24.md — § 19.
func (a *Analyzer) ReferenceLayoutRequirementOf(facts ReferenceFacts) (layout.LayoutRequirement, string) {
	referent := facts.Referent
	reference := Type{Name: referenceTypeName(referent, facts.MutableAuthority), Kind: ReferenceType, Element: &referent, ReferenceMutable: facts.MutableAuthority}
	requirement := a.LayoutRequirementOf(reference)
	policy, missing := layout.SelectReferencePolicy(referenceRepresentationFacts(facts))
	requirement.ReferencePolicy = policy
	return requirement, missing
}

// referenceRepresentationFacts copies the P15 facts layout selection reads.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — § 31.
func referenceRepresentationFacts(facts ReferenceFacts) layout.ReferenceRepresentationFacts {
	return layout.ReferenceRepresentationFacts{
		Validity:             string(facts.Validity),
		ProofProvenance:      facts.ProofProvenance,
		InvalidationDomain:   uint32(facts.InvalidationDomain),
		EpochDependency:      uint32(facts.EpochDependency),
		OrdinaryAddressSpace: facts.AddressSpace == AddressSpaceOrdinary,
		AddressStability:     string(facts.AddressStability),
		ProvenanceKnown:      facts.Provenance != "" && facts.Provenance != ReferenceProvenanceUnknown,
	}
}
