package layout

// Reference representation policies (layout.md § 22(6)).
const (
	ReferencePolicyProven       = "proven"
	ReferencePolicyDynamicEpoch = "dynamic-epoch"
)

// ReferenceRepresentationFacts are the P15 facts that decide one safe
// reference's representation. They are copied from the compiler's resolved
// reference plan; layout never reruns borrow or lifetime analysis.
type ReferenceRepresentationFacts struct {
	// Validity is the P15 policy: "proven", "dynamic-epoch" or empty.
	Validity string
	// ProofProvenance names the closed proof of a proven reference.
	ProofProvenance string
	// InvalidationDomain and EpochDependency name the protection path of a
	// dynamic-epoch reference; zero is absent.
	InvalidationDomain uint32
	EpochDependency    uint32
	// OrdinaryAddressSpace is true for the ordinary data address space.
	OrdinaryAddressSpace bool
	// AddressStability is Movable, Stable, Fixed or Unknown (storage.md § 14).
	AddressStability string
	// ProvenanceKnown is false for an unknown origin.
	ProvenanceKnown bool
}

// SelectReferencePolicy chooses the representation of one safe reference
// (P24-24): the address-only proven form only when the P15 proof is closed
// and names its provenance, the origin is known, its address stability is
// known and it lives in the ordinary data space; the dynamic-epoch form only
// with both an invalidation domain and an epoch dependency (its protection
// path). Anything else selects nothing and keeps the layout unsupported with
// the missing fact; a RawPtr layout is never substituted.
// Rules: rules/memory/layout.md — §§ 22(2), 22(5)–(6);
// rules/mlir/packages/sec-mlir-dialect_package24.md — § 19;
// rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 24, 31.
func SelectReferencePolicy(facts ReferenceRepresentationFacts) (policy string, missing string) {
	if !facts.OrdinaryAddressSpace {
		return "", "a reference outside the ordinary data address space has no selected representation (layout.md § 23(5))"
	}
	switch facts.Validity {
	case ReferencePolicyProven:
		switch {
		case facts.ProofProvenance == "":
			return "", "proven reference without a named closed proof"
		case !facts.ProvenanceKnown:
			return "", "proven reference with an unknown origin"
		case facts.AddressStability == "" || facts.AddressStability == "Unknown":
			return "", "proven reference with unknown address stability"
		}
		return ReferencePolicyProven, ""
	case ReferencePolicyDynamicEpoch:
		if facts.InvalidationDomain == 0 || facts.EpochDependency == 0 {
			return "", "dynamic-epoch reference without an invalidation domain and epoch dependency"
		}
		return ReferencePolicyDynamicEpoch, ""
	}
	return "", "reference is neither proven nor dynamically checkable"
}
