package target

import (
	"fmt"
	"strings"
)

// SafetyCheckPolicy preserves mandatory safety independently of runtime size,
// allocation availability, optimization settings and panic realization. It is a
// resolved compiler policy, not a project/build-option override surface.
// Rules: rules/platform/target_profiles.md §12.
type SafetyCheckPolicy string

// StaticProofOrDynamicCheck is the sole Sec 0.1 safety policy: a mandatory
// condition is proven by its owning analysis or remains dynamically checked.
// It neither selects a runtime implementation nor changes a failure's semantics.
// Rules: rules/platform/target_profiles.md §§6,12-13.
const StaticProofOrDynamicCheck SafetyCheckPolicy = "static-proof-or-dynamic-check"

// SafetyPolicy returns the mandatory policy of every canonical resolved family.
// Derived profiles retain their base family's safety obligation; no allocation,
// runtime, context or build-profile flag can supply a weaker policy here.
// Callers still validate the complete profile against its selected Definition.
// Rules: rules/platform/target_profiles.md §§4,6,12,23-24,30.
func (profile ResolvedTargetProfile) SafetyPolicy() (SafetyCheckPolicy, error) {
	if strings.TrimSpace(profile.TargetProfileIdentity) == "" {
		return "", fmt.Errorf("safety policy requires a resolved target-profile identity")
	}
	switch profile.BaseProfileFamily {
	case FamilyHosted, FamilyRTOS, FamilyBareMetal:
		return StaticProofOrDynamicCheck, nil
	}
	return "", fmt.Errorf("safety policy requires a canonical base profile family, got %q", profile.BaseProfileFamily)
}

// CanElideMandatoryCheck grants omission only when the owning rules/analysis
// already prove this condition cannot fail. This consumes a proof decision; it
// does not derive proof from profile labels, absent runtimes or optimization.
// Without that proof the dynamic check remains required. An invalid policy
// returns no elision permission, even if a caller mishandles the error. Concrete
// check lowering and legality of its failure path remain with their owners.
// Rules: rules/platform/target_profiles.md §§12-13.
func (policy SafetyCheckPolicy) CanElideMandatoryCheck(ownerProvesCannotFail bool) (bool, error) {
	if policy != StaticProofOrDynamicCheck {
		return false, fmt.Errorf("invalid safety policy %q: mandatory safety requires static proof or a dynamic check", policy)
	}
	return ownerProvesCannotFail, nil
}
