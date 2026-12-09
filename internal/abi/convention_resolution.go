package abi

import "fmt"

// SystemCEquivalence is the selected plan's explicit declaration that its
// system convention may use the selected C physical convention. All identities
// and the declaration's provenance are retained; names alone are not evidence.
// This is resolver input from the plan producer, not a proof inferred here.
// Rules: rules/platform/abi.md — §§3,4.2–4.3.
type SystemCEquivalence struct {
	PlanIdentity string
	CModel       string
	SystemModel  string
	Provenance   string
}

// ResolvedConventions is an immutable, complete family selection for one plan.
// Identity and physical reuse are separate queries so reuse never erases a
// source-facing system contract. Zero is unresolved and cannot be queried.
// Rules: rules/platform/abi.md — §§3–4,31.
type ResolvedConventions struct {
	plan           string
	sec, c, system ConventionIdentity
	equivalence    SystemCEquivalence
	reusesC        bool
}

// ResolveConventions resolves all three families from explicit selected-model
// inputs. Missing/duplicate families fail rather than inheriting another family
// or a host/backend default. System can reuse C only through a declaration
// bound to this exact plan and both selected models. No partial result escapes.
// Model qualification and physical classification remain the producer's job.
// Rules: rules/platform/abi.md — §§3–4,31.
func ResolveConventions(plan string, selections []ConventionIdentity, equivalence *SystemCEquivalence) (ResolvedConventions, error) {
	if err := validateIdentityComponent("CompilationPlan identity", plan); err != nil {
		return ResolvedConventions{}, err
	}
	result := ResolvedConventions{plan: plan}
	seen := map[ConventionFamily]bool{}
	for _, selection := range selections {
		if err := selection.Validate(); err != nil {
			return ResolvedConventions{}, fmt.Errorf("ABI selection for plan %q: %w", plan, err)
		}
		if seen[selection.Family] {
			return ResolvedConventions{}, fmt.Errorf("plan %q has duplicate %s ABI selection", plan, selection.Family)
		}
		seen[selection.Family] = true
		switch selection.Family {
		case ConventionSec:
			result.sec = selection
		case ConventionC:
			result.c = selection
		case ConventionSystem:
			result.system = selection
		}
	}
	for _, family := range []ConventionFamily{ConventionSec, ConventionC, ConventionSystem} {
		if !seen[family] {
			return ResolvedConventions{}, fmt.Errorf("plan %q has no explicit %s ABI selection", plan, family)
		}
	}
	if equivalence != nil {
		if equivalence.PlanIdentity != plan || equivalence.CModel != result.c.Model || equivalence.SystemModel != result.system.Model {
			return ResolvedConventions{}, fmt.Errorf("system/C ABI equivalence does not match plan %q and its selected models", plan)
		}
		if err := validateIdentityComponent("system/C ABI equivalence provenance", equivalence.Provenance); err != nil {
			return ResolvedConventions{}, err
		}
		result.equivalence = *equivalence
		result.reusesC = true
	}
	return result, nil
}

// PlanIdentity identifies the exact plan that owns the selection. Empty means
// unresolved; it does not identify a default or a compatible neighboring plan.
// Rules: rules/platform/abi.md — §§3,31.
func (resolved ResolvedConventions) PlanIdentity() string { return resolved.plan }

// Identity returns the independently selected source-facing family contract,
// including system's own identity even when physical C reuse is authorized.
// Rules: rules/platform/abi.md — §§3–4.
func (resolved ResolvedConventions) Identity(family ConventionFamily) (ConventionIdentity, error) {
	if resolved.plan == "" {
		return ConventionIdentity{}, fmt.Errorf("ABI conventions have not been resolved for a CompilationPlan")
	}
	switch family {
	case ConventionSec:
		return resolved.sec, nil
	case ConventionC:
		return resolved.c, nil
	case ConventionSystem:
		return resolved.system, nil
	default:
		return ConventionIdentity{}, fmt.Errorf("invalid ABI family %q", family)
	}
}

// PhysicalConvention returns the explicit physical model selection, applying
// only the plan's declared system/C reuse. It performs no ABI classification
// and never treats equal names as authorization to change families.
// Rules: rules/platform/abi.md — §§3,4.3.
func (resolved ResolvedConventions) PhysicalConvention(family ConventionFamily) (ConventionIdentity, error) {
	identity, err := resolved.Identity(family)
	if err != nil {
		return ConventionIdentity{}, err
	}
	if family == ConventionSystem && resolved.reusesC {
		return resolved.c, nil
	}
	return identity, nil
}

// Equivalence returns detached provenance for explicit system/C physical reuse.
// Absence remains distinct from an inferred or assumed equivalence.
// Rules: rules/platform/abi.md — §§3,4.3,31.
func (resolved ResolvedConventions) Equivalence() (SystemCEquivalence, bool) {
	return resolved.equivalence, resolved.reusesC
}
