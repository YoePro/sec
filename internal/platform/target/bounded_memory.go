package target

import (
	"fmt"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// resolveBoundedMemory applies the independent default and mandatory constraint.
// Rules: rules/platform/target_profiles.md §41B(1)-(3).
func resolveBoundedMemory(definition Definition, selection layout.BoundedMemoryFacts) (layout.BoundedMemoryFacts, error) {
	if selection.Policy != "" && selection.Policy != layout.BoundedMemoryPermissive && selection.Policy != layout.BoundedMemoryStrict {
		return layout.BoundedMemoryFacts{}, diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "unknown bounded_memory policy %q", selection.Policy)
	}
	if source := definition.MandatoryBoundedMemoryStrict; source != "" {
		if selection.Policy == layout.BoundedMemoryPermissive {
			return layout.BoundedMemoryFacts{}, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "[%s].bounded_memory cannot weaken mandatory strict policy from %s", selection.Provenance, source)
		}
		return layout.BoundedMemoryFacts{Policy: layout.BoundedMemoryStrict, Provenance: source}, nil
	}
	return selection.WithDefault(), nil
}

// validateBoundedMemory checks a frozen policy before profile publication.
// Rules: rules/platform/target_profiles.md §§28,41B(2)-(3).
func validateBoundedMemory(definition Definition, facts layout.BoundedMemoryFacts) error {
	if facts.Provenance == "" || (facts.Policy != layout.BoundedMemoryPermissive && facts.Policy != layout.BoundedMemoryStrict) ||
		(facts.Provenance == "default" && facts.Policy != layout.BoundedMemoryPermissive) {
		return fmt.Errorf("invalid frozen bounded-memory policy or provenance")
	}
	canonical, err := resolveBoundedMemory(definition, facts)
	if err != nil {
		return err
	}
	if canonical != facts {
		return fmt.Errorf("bounded-memory policy disagrees with mandatory target constraint")
	}
	return nil
}
