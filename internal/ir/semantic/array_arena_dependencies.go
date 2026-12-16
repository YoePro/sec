package semantic

import (
	"fmt"
	"sort"
)

// verifyArrayArenaDependencies follows owning-array backing dependencies through
// moves and CFG joins. A selected explicit Arena controls raw storage, while the
// array destruction plan destroys elements before ending that dependency. A raw
// domain-end marker alone cannot prove element destruction. Clear
// alone retains backing. A failed allocation/growth establishes no dependency.
// Explicit capabilities cannot be selected or consumed after terminal Arena
// invalidation; Reset preserves authority. Ended domains join conservatively.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_arena_v19.md — §§11–18.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§59,104,160;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§30–37,54.
func verifyArrayArenaDependencies(module *Module, fn *Function) error {
	parents := map[uint32]uint32{}
	arenaDomains := map[uint32]bool{}
	valueTypes := map[ValueID]TypeID{}
	for _, p := range fn.Parameters {
		valueTypes[p.Value.ID] = p.Value.Type
	}
	definitions := map[ValueID]Operation{}
	blocks := map[BlockID]*Block{}
	for _, block := range fn.Blocks {
		blocks[block.ID] = block
		for _, parameter := range block.Parameters {
			valueTypes[parameter.ID] = parameter.Type
		}
		for _, op := range block.Operations {
			if op.AllocationContext != nil && op.AllocationContext.Origin == ContextExplicitArena {
				arenaDomains[op.AllocationContext.Domain] = true
			}
			for _, result := range op.Results {
				definitions[result.ID] = op
				valueTypes[result.ID] = result.Type
			}
			if (op.Kind == OpDynamicArrayGrowBacking || op.Kind == OpDynamicArrayAllocate) && op.AllocationContext != nil && op.AllocationContext.Origin == ContextExplicitArena {
				if op.Backing == nil || op.Backing.Origin != "Arena" || op.Backing.Authority != "Arena" || op.Backing.Domain == op.AllocationContext.Domain {
					return fmt.Errorf("%s requires a distinct array domain backed by its selected Arena authority", op.Kind)
				}
				parent := op.AllocationContext.Domain
				if previous, exists := parents[op.Backing.Domain]; exists && previous != parent {
					return fmt.Errorf("array domain #%d changes its selected Arena dependency", op.Backing.Domain)
				}
				parents[op.Backing.Domain] = parent
			}
		}
	}
	if len(arenaDomains) == 0 {
		return nil
	}
	// Keys distinguish SSA owners from writable owner Places. Existing P17
	// path resolution identifies equivalent projections of a storage root.
	valueKey := func(id ValueID) string { return fmt.Sprintf("value:%%%d", id) }
	placeKey := func(id ValueID) string {
		root, path, ok := ownedPlace(id, definitions)
		if !ok {
			return fmt.Sprintf("unresolved-place:%%%d", id)
		}
		return root + "/" + path.String()
	}
	trackedKey := func(id ValueID) string {
		typ, _ := module.Types.Lookup(valueTypes[id])
		if typ.Kind == TypePlace {
			return placeKey(id)
		}
		return valueKey(id)
	}
	type registration struct {
		facts CleanupFacts
		owner string
	}
	var registrations []registration
	for _, b := range fn.Blocks {
		for _, op := range b.Operations {
			if op.Kind == OpCleanupTrackOwned {
				registrations = append(registrations, registration{*op.Cleanup, trackedKey(op.Operands[0])})
			}
		}
	}
	sort.Slice(registrations, func(i, j int) bool { return registrations[i].facts.Ordinal > registrations[j].facts.Ordinal })
	type state struct {
		owners  map[string]map[uint32]bool
		arenas  map[string]map[uint32]bool
		actions map[uint32]bool
		ended   map[uint32]bool
	}
	clone := func(source state) state {
		copy := state{owners: map[string]map[uint32]bool{}, arenas: map[string]map[uint32]bool{}, actions: map[uint32]bool{}, ended: map[uint32]bool{}}
		for owner, domains := range source.owners {
			copy.owners[owner] = map[uint32]bool{}
			for domain := range domains {
				copy.owners[owner][domain] = true
			}
		}
		for owner, domains := range source.arenas {
			copy.arenas[owner] = map[uint32]bool{}
			for domain := range domains {
				copy.arenas[owner][domain] = true
			}
		}
		for domain := range source.ended {
			copy.ended[domain] = true
		}
		for action := range source.actions {
			copy.actions[action] = true
		}
		return copy
	}
	incoming := map[BlockID]state{fn.Entry: clone(state{})}
	pending := []BlockID{fn.Entry}
	processed := map[BlockID]bool{}
	for len(pending) > 0 {
		id := pending[0]
		pending = pending[1:]
		live := clone(incoming[id])
		processed[id] = true
		checkInvalidation := func(domain uint32, kind OpKind) error {
			for _, domains := range live.owners {
				for array := range domains {
					if domain != 0 && parents[array] == domain {
						return fmt.Errorf("%s invalidates Arena domain #%d while owning array domain #%d remains live; destroy the array first", kind, domain, array)
					}
				}
			}
			return nil
		}
		checkOwnerInvalidation := func(owner string, kind OpKind) error {
			for domain := range live.arenas[owner] {
				if err := checkInvalidation(domain, kind); err != nil {
					return err
				}
				live.ended[domain] = true
			}
			return nil
		}
		var successOwner string
		var successDomain uint32
		var createdDomain uint32
		for _, op := range blocks[id].Operations {
			if context := op.AllocationContext; context != nil && context.Origin == ContextExplicitArena && live.ended[context.Domain] {
				return fmt.Errorf("%s uses an allocation context from ended Arena domain #%d", op.Kind, context.Domain)
			}

			move := func(destination, source string) {
				live.owners[destination] = live.owners[source]
				delete(live.owners, source)
				live.arenas[destination] = live.arenas[source]
				delete(live.arenas, source)
			}
			if op.Backing != nil && (op.Kind == OpArenaReset || op.Kind == OpArenaRelease || op.Kind == OpArenaDestroy || op.Kind == OpStorageEndDomain || op.Kind == OpStorageAdvanceEpoch || op.Kind == OpStorageReclaim) {
				if err := checkInvalidation(op.Backing.Domain, op.Kind); err != nil {
					return err
				}
				if arenaDomains[op.Backing.Domain] && (op.Kind == OpArenaRelease || op.Kind == OpArenaDestroy || op.Kind == OpStorageEndDomain || op.Kind == OpStorageReclaim) {
					live.ended[op.Backing.Domain] = true
				}
			}
			switch op.Kind {
			case OpArenaCreateBorrowed, OpArenaCreateDefault, OpArenaCreateOwnedFixed, OpArenaCreateGrowable:
				if op.Backing != nil && arenaDomains[op.Backing.Domain] {
					domain := op.Backing.Domain
					live.arenas[valueKey(op.Results[0].ID)] = map[uint32]bool{domain: true}
					if op.Kind == OpArenaCreateOwnedFixed || op.Kind == OpArenaCreateGrowable {
						createdDomain = domain
					} else {
						delete(live.ended, domain)
					}
				}
			case OpAllocationContextFromArena:
				live.arenas[placeKey(op.Operands[0])] = map[uint32]bool{op.AllocationContext.Domain: true}
			case OpDynamicArrayAllocate, OpDynamicArrayGrowBacking:
				if op.Backing != nil && parents[op.Backing.Domain] != 0 {
					successDomain = op.Backing.Domain
					if op.Kind == OpDynamicArrayAllocate {
						successOwner = valueKey(op.Results[0].ID)
					} else {
						successOwner = placeKey(op.Operands[0])
					}
				}
			case OpOwnMove:
				move(valueKey(op.Results[0].ID), valueKey(op.Operands[0]))
			case OpOwnMoveFromPlace:
				move(valueKey(op.Results[0].ID), placeKey(op.Operands[0]))
			case OpOwnInitializePlace, OpOwnReplacePlace:
				if op.Kind == OpOwnReplacePlace {
					if err := checkOwnerInvalidation(placeKey(op.Operands[0]), op.Kind); err != nil {
						return err
					}
				}
				move(placeKey(op.Operands[0]), valueKey(op.Operands[1]))
			case OpOwnDestroyPlace:
				if err := checkOwnerInvalidation(placeKey(op.Operands[0]), op.Kind); err != nil {
					return err
				}
				delete(live.owners, placeKey(op.Operands[0]))
				delete(live.arenas, placeKey(op.Operands[0]))
			case OpOwnDestroyValue, OpOwnDiscard:
				if err := checkOwnerInvalidation(valueKey(op.Operands[0]), op.Kind); err != nil {
					return err
				}
				delete(live.arenas, valueKey(op.Operands[0]))
				delete(live.owners, valueKey(op.Operands[0]))
			case OpCleanupTrackOwned:
				live.actions[op.Cleanup.Action] = true
			case OpCleanupCancel:
				delete(live.actions, op.Cleanup.Action)
			case OpCleanupRunScope, OpCleanupRunFunction:
				for _, registration := range registrations {
					eligible := op.Kind == OpCleanupRunFunction
					for _, scope := range op.Cleanup.Scopes {
						eligible = eligible || scope == registration.facts.Scope
					}
					if !eligible || !live.actions[registration.facts.Action] {
						continue
					}
					if err := checkOwnerInvalidation(registration.owner, op.Kind); err != nil {
						return err
					}
					delete(live.owners, registration.owner)
					delete(live.arenas, registration.owner)
					delete(live.actions, registration.facts.Action)
				}
			}
			for edge, target := range op.Successors {
				out := clone(live)
				if createdDomain != 0 && op.Kind == OpCondBranch && edge == 1 {
					delete(out.ended, createdDomain)
				}
				if successDomain != 0 && op.Kind == OpCondBranch && edge == 1 {
					if out.owners[successOwner] == nil {
						out.owners[successOwner] = map[uint32]bool{}
					}
					out.owners[successOwner][successDomain] = true
				}
				// Transfer owned block arguments simultaneously, preserving swaps.
				beforeArguments := clone(out)
				for index, argument := range target.Arguments {
					parameter := blocks[target.Block].Parameters[index]
					if parameter.Ownership == OwnershipOwned {
						delete(out.owners, valueKey(argument))
						delete(out.arenas, valueKey(argument))
					}
				}
				for index, argument := range target.Arguments {
					parameter := blocks[target.Block].Parameters[index]
					if parameter.Ownership == OwnershipOwned {
						if domains := beforeArguments.arenas[valueKey(argument)]; len(domains) != 0 {
							out.arenas[valueKey(parameter.ID)] = domains
						}
						if domains := beforeArguments.owners[valueKey(argument)]; len(domains) != 0 {
							out.owners[valueKey(parameter.ID)] = domains
						}
					}
				}
				next, exists := incoming[target.Block]
				if !exists {
					next = clone(state{})
					incoming[target.Block] = next
				}
				changed := false
				for owner, domains := range out.owners {
					if next.owners[owner] == nil {
						next.owners[owner] = map[uint32]bool{}
					}
					for domain := range domains {
						if !next.owners[owner][domain] {
							next.owners[owner][domain] = true
							changed = true
						}
					}
				}
				for owner, domains := range out.arenas {
					if next.arenas[owner] == nil {
						next.arenas[owner] = map[uint32]bool{}
					}
					for domain := range domains {
						if !next.arenas[owner][domain] {
							next.arenas[owner][domain] = true
							changed = true
						}
					}
				}
				for domain := range out.ended {
					if !next.ended[domain] {
						next.ended[domain] = true
						changed = true
					}
				}
				for action := range out.actions {
					if !next.actions[action] {
						next.actions[action] = true
						changed = true
					}
				}
				if !processed[target.Block] || changed {
					pending = append(pending, target.Block)
				}
			}
		}
	}
	return nil
}
