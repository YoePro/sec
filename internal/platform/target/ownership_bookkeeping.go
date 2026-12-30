package target

import (
	"fmt"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// resolveOwnershipBookkeeping applies the default and the mandatory
// constraint, independently of the profile family and of bounded memory.
// Rules: rules/platform/target_profiles.md §41C(1)-(4).
func resolveOwnershipBookkeeping(definition Definition, selection layout.OwnershipBookkeepingFacts) (layout.OwnershipBookkeepingFacts, error) {
	switch selection.Policy {
	case "", layout.OwnershipBookkeepingAllowed, layout.OwnershipBookkeepingForbidden:
	default:
		return layout.OwnershipBookkeepingFacts{}, diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "unknown ownership_bookkeeping policy %q", selection.Policy)
	}
	if source := definition.MandatoryOwnershipBookkeepingForbidden; source != "" {
		if selection.Policy == layout.OwnershipBookkeepingAllowed {
			return layout.OwnershipBookkeepingFacts{}, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "[%s].ownership_bookkeeping = \"allowed\" cannot weaken the mandatory prohibition from %s", selection.Provenance, source)
		}
		return layout.OwnershipBookkeepingFacts{Policy: layout.OwnershipBookkeepingForbidden, Provenance: source}, nil
	}
	return selection.WithDefault(), nil
}

// validateOwnershipBookkeeping checks a frozen policy before publication.
// Rules: rules/platform/target_profiles.md §§28,41C(2)-(3).
func validateOwnershipBookkeeping(definition Definition, facts layout.OwnershipBookkeepingFacts) error {
	if facts.Policy == "" || facts.Provenance == "" || (facts.Provenance == "default" && facts.Policy != layout.OwnershipBookkeepingAllowed) {
		return fmt.Errorf("invalid frozen ownership-bookkeeping policy or provenance")
	}
	canonical, err := resolveOwnershipBookkeeping(definition, facts)
	if err != nil {
		return err
	}
	if canonical != facts {
		return fmt.Errorf("ownership-bookkeeping policy disagrees with the mandatory target constraint")
	}
	return nil
}
