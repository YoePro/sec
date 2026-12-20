package sema

// recordArenaBackingFacts maps the resolved backing policy to the existing
// storage vocabulary. Authority over the Arena's allocations does not confer
// ownership of a borrowed buffer. An unresolved provider supplies neither a
// reclamation contract nor a memory space. Later operations retain the exact
// creation backing Place, independently of receiver bindings and epochs.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§9–20,72–76;
// rules/memory/storage.md — §§9,12–14,16; rules/memory/arena.md — §§10,40,45,131.
func (a *Analyzer) recordArenaBackingFacts(plan *ResolvedArenaOperationPlan) {
	plan.StorageOrigin = StorageOriginArena
	plan.AddressStability = AddressStabilityStable
	plan.MemorySpace = AddressSpaceOrdinary
	switch plan.BackingKind {
	case "borrowed", ArenaBackingCallerSupplied:
		plan.ReclamationAuthority = ReclamationExternalOwner
	case "none":
		plan.ReclamationAuthority = ReclamationNone
	default:
		plan.ReclamationAuthority = ReclamationUnknown
		plan.MemorySpace = AddressSpaceNone
		if plan.ProviderPlan != "" {
			// Owned backing from a resolved provider: the Arena value
			// returns every chunk through it (arena.md §§ 12(9), 45(1)).
			plan.ReclamationAuthority = ReclamationOwningValue
			plan.MemorySpace = AddressSpaceOrdinary
		}
	}
	if plan.Operation != ArenaOperationCreate && plan.BackingKind == "borrowed" {
		for _, creation := range a.arenaOperationPlans {
			if creation.Operation == ArenaOperationCreate && creation.Domain == plan.Domain && creation.Backing != nil {
				backing := snapshotArenaPlanPlace(*creation.Backing)
				plan.Backing = &backing
				break
			}
		}
	}
	if plan.Backing != nil && plan.Backing.AddressSpace != AddressSpaceNone {
		plan.MemorySpace = plan.Backing.AddressSpace
	}
}
