package sema

import "testing"

// TestArenaCleanupAllocationCoverage admits only compiler-owned Arena Release,
// never a user resource merely spelled Arena or a custom cleanup function.
// Rules: rules/memory/arena.md §§43–46; rules/memory/allocation.md §§2(6),24(6).
func TestArenaCleanupAllocationCoverage(t *testing.T) {
	arena := builtinTypes()["Arena"]
	if !allocationCleanupCovered(arena) || TriviallyDestructible(arena) {
		t.Fatal("Arena Release must be allocation-free and nontrivial")
	}
	for _, mutate := range []func(*Type){
		func(typ *Type) { typ.Declared = true; typ.CustomFree = true },
		func(typ *Type) { typ.Module = "user"; typ.CustomFree = true },
		func(typ *Type) { typ.Name = "Resource"; typ.CustomFree = true },
	} {
		other := arena
		mutate(&other)
		if allocationCleanupCovered(other) {
			t.Fatalf("unproven user cleanup: %+v", other)
		}
	}
}
