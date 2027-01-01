package target

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// ProfileFingerprints describe resolved profile meaning, independently of scalar
// architecture/ABI fingerprints. Consumers combine only their relevant domain
// keys; Profile is the conservative composite for the complete represented profile.
// These hashes establish neither physical qualification nor executable validity.
// Rules: rules/platform/target_profiles.md §§33-34; rules/platform/platform_model.md §23.
type ProfileFingerprints struct {
	Identity            string            `json:"identity"`
	Allocation          string            `json:"allocation"`
	Capabilities        string            `json:"capabilities"`
	Safety              string            `json:"safety"`
	Resources           string            `json:"resources"`
	ResourceConstraints map[string]string `json:"resource_constraints"`
	Profile             string            `json:"profile"`
}

// ProfileFingerprints validates the supplied profile before computing detached,
// canonical fingerprints of every represented semantic fact. Descriptive
// provenance normally does not alter resolved meaning. MD-152 §41B(3)
// includes bounded-memory provenance explicitly.
// Resource queries provide canonical units, bound states and runtime contracts;
// no configuration or host facts are resolved again by the fingerprint encoder.
// A system-heap record enters through its identity, which includes its digest.
// Future capability/provider fields must extend this projection before use.
// Rules: rules/platform/target_profiles.md §§12,21,23,28,33-34;
// rules/platform/platform_model.md §23; § 41A(9).
func (definition Definition) ProfileFingerprints(profile ResolvedTargetProfile) (ProfileFingerprints, error) {
	if err := ValidateTargetProfile(definition, profile); err != nil {
		return ProfileFingerprints{}, err
	}
	safety, err := profile.SafetyPolicy()
	if err != nil {
		return ProfileFingerprints{}, err
	}
	fingerprints := ProfileFingerprints{
		Identity:     profileFactDigest("identity", profile.TargetProfileIdentity, profile.BaseProfileFamily, profile.BoundedMemory, profile.OwnershipBookkeeping),
		Capabilities: profileFactDigest("capabilities", profile.Capabilities),
		Safety:       profileFactDigest("safety", safety),
		Allocation: profileFactDigest("allocation", profile.AllocationPolicy, profile.AllocationAvailability,
			profile.AllocationActivation, profile.AllocationContextKind, profile.ProviderIdentity, profile.Heap.Identity(), profile.BoundedMemory),
		ResourceConstraints: make(map[string]string),
	}
	for _, resource := range []CountResource{
		MaximumTasks, MaximumDetachedTasks, MaximumTasksPerParent, MaximumThreads, SchedulerQueueCapacity,
	} {
		constraint, err := profile.CountConstraint(resource)
		if err != nil {
			return ProfileFingerprints{}, err
		}
		fingerprints.ResourceConstraints[string(resource)] = resourceConstraintFingerprint(constraint)
	}
	for _, resource := range []ByteResource{
		MainStackBudget, ThreadStackBudget, TaskStackBudget, InterruptStackBudget, StaticStorageBudget, HeapBudget,
	} {
		constraint, err := profile.ByteConstraint(resource)
		if err != nil {
			return ProfileFingerprints{}, err
		}
		fingerprints.ResourceConstraints[string(resource)] = resourceConstraintFingerprint(constraint)
	}
	// encoding/json sorts string map keys; producer enumeration order cannot
	// change the resource aggregate or composite profile identity.
	fingerprints.Resources = profileFactDigest("resources", fingerprints.ResourceConstraints)
	fingerprints.Profile = profileFactDigest("profile", fingerprints.Identity, fingerprints.Allocation, fingerprints.Capabilities, fingerprints.Safety, fingerprints.Resources)
	return fingerprints, nil
}

// resourceConstraintFingerprint retains independent state/value/unit, policy,
// stack-model identity and every runtime binding/exhaustion fact. Provenance
// explains these facts but does not change their semantic meaning.
// Rules: rules/platform/target_profiles.md §§14-18,21,33-34; rules/platform/platform_model.md §23.
func resourceConstraintFingerprint[Unit resourceUnit](constraint ResourceConstraint[Unit]) string {
	runtime := constraint.Enforcement.Runtime
	runtime.Provenance = ""
	return profileFactDigest("resource", constraint.Resource, constraint.LimitIdentity(),
		constraint.Enforcement.Mode, constraint.StackModelIdentity, runtime)
}

// profileFactDigest domain-separates the internal hash schema. The closed fact
// projection contains only JSON-encodable value data, never mutable producer maps
// or opaque host objects. This is not a new source or separate-compilation format.
// Rules: rules/platform/target_profiles.md §33; rules/platform/platform_model.md §23.
func profileFactDigest(domain string, facts ...any) string {
	encoded, _ := json.Marshal(append([]any{"sec.profile-fingerprint/1", domain}, facts...))
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}
