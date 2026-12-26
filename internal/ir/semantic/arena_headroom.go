package semantic

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/sema"
)

// arenaHeadroomProofPrefix marks the provenance of an MD-153 guard proof.
const arenaHeadroomProofPrefix = "has-reset-headroom@"

// buildArenaHeadroom lowers a HasResetHeadroom read of an Arena held in a
// local owner created in this function to the read-only observation: the
// owner Place, the current state version and epoch unchanged, transition
// none, and one bool result computed by the runtime predicate. A receiver
// outside that subset stops at a named boundary; no boolean is fabricated.
// Rules: rules/memory/arena.md — § 132(3)-(5), § 132(11).
func (fb *functionBuilder) buildArenaHeadroom(e *ast.MemberExpression, plan sema.ResolvedArenaHeadroomObservation) (builtValue, error) {
	token := e.Property.Token
	if _, owned := fb.arenaOwned[plan.InvalidationDomain]; fb.owner.maxPackage < arenaLoweringPackage && !(fb.owner.nativeOwnedArena && (owned || plan.Received || plan.CallerSupplied || fb.arenaDefaults[plan.InvalidationDomain])) {
		return builtValue{}, fb.unsupported("Arena operations require package 19", token)
	}
	if len(plan.Unresolved) != 0 {
		return builtValue{}, fb.unsupported("Arena.HasResetHeadroom with unresolved plan facts ("+plan.Unresolved[0]+")", token)
	}
	retained, borrowed := fb.arenaBorrows[plan.InvalidationDomain]
	provider, defaulted := fb.arenaDefaultProviders[plan.InvalidationDomain]
	defaulted = defaulted && fb.arenaDefaults[plan.InvalidationDomain]
	owned, ownedHere := fb.arenaOwned[plan.InvalidationDomain]
	// P19-20: an Arena reached through a reference parameter observes its
	// caller-supplied domain through its current holder's referent Place.
	parameter, _ := e.Object.(*ast.Identifier)
	callerSupplied := plan.CallerSupplied
	received := plan.Received && !borrowed && !defaulted && !ownedHere
	if !borrowed && !defaulted && !ownedHere && !callerSupplied && !received {
		return builtValue{}, fb.unsupported("Arena.HasResetHeadroom of an Arena neither created in this function nor received by value or reference", token)
	}
	place, projected, err := fb.projectedArenaPlace(e.Object)
	if err != nil {
		return builtValue{}, err
	}
	if projected {
		fb.startReceivedArenaState(plan.InvalidationDomain)
		callerSupplied = callerSupplied && !borrowed && !defaulted && !ownedHere
	} else if callerSupplied && !borrowed && !defaulted && !ownedHere {
		referent, _, _, err := fb.derefWholeHolder(parameter)
		if err != nil {
			return builtValue{}, err
		}
		place = referent
		if fb.arenaStates == nil {
			fb.arenaStates = map[sema.InvalidationDomainID]uint32{}
		}
		if fb.arenaStates[plan.InvalidationDomain] == 0 {
			fb.arenaStates[plan.InvalidationDomain] = 1
		}
	} else {
		callerSupplied = false
		owned, stored := fb.ownedStorageOf(e.Object)
		if !stored {
			return builtValue{}, fb.unsupported("Arena.HasResetHeadroom of an owner without local storage", token)
		}
		if received {
			fb.startReceivedArenaState(plan.InvalidationDomain)
		}
		place = fb.ownedStoragePlace(owned, token)
	}
	state, numbered := fb.arenaStates[plan.InvalidationDomain]
	if !numbered || state == 0 || plan.Epoch == 0 {
		return builtValue{}, fb.unsupported("Arena.HasResetHeadroom without a numbered owner state", token)
	}
	facts := &ArenaOperationFacts{StateBefore: state, StateAfter: state, EpochBefore: uint32(plan.Epoch), EpochAfter: uint32(plan.Epoch),
		BackingKind: "borrowed", GrowthKind: "fixed", RetainedBorrow: retained,
		Headroom: &ArenaHeadroomFacts{Proof: plan.Proof, LogicalEpochBits: plan.LogicalEpochBits, Query: plan.Query}}
	backing := arenaBackingFacts(sema.ResolvedArenaOperationPlan{
		InvalidationDomain: plan.InvalidationDomain,
		StorageOrigin:      sema.StorageOriginArena, BackingRelation: sema.BackingRelationBorrowed,
		ReclamationAuthority: sema.ReclamationExternalOwner,
		AddressStability:     sema.AddressStabilityStable, MemorySpace: sema.AddressSpaceOrdinary,
	}, sema.BackingTransitionNone)
	if callerSupplied {
		facts.BackingKind, facts.GrowthKind, facts.RetainedBorrow = sema.ArenaBackingCallerSupplied, sema.ArenaBackingCallerSupplied, 0
	} else if received {
		// A by-value Arena from another function owns its domain and
		// returns whatever backing it holds through the received provider.
		facts.BackingKind, facts.GrowthKind, facts.RetainedBorrow, facts.ProviderPlan = sema.ArenaBackingReceived, sema.ArenaBackingReceived, 0, fb.owner.analyzer.ReceivedArenaProvider()
		backing.Relation, backing.Authority = string(sema.BackingRelationOwned), string(sema.ReclamationOwningValue)
	} else if ownedHere {
		// An Arena.WithCapacity/Growable owner reclaims its chunks itself.
		facts.BackingKind, facts.GrowthKind, facts.RetainedBorrow, facts.ProviderPlan = "owned", owned.growth, 0, owned.provider
		backing.Relation, backing.Authority = string(sema.BackingRelationOwned), string(sema.ReclamationOwningValue)
	} else if !borrowed {
		facts.BackingKind, facts.RetainedBorrow, facts.ProviderPlan = "none", 0, provider
		backing.Relation, backing.Authority = string(sema.BackingRelationOwned), string(sema.ReclamationNone)
	}
	boolean, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	loc := location(token)
	result := fb.newValue(boolean, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: OpArenaHasResetHeadroom, Operands: []ValueID{place.id}, Results: []Value{result}, Location: loc, Arena: facts, Backing: backing})
	return builtValue{id: result.ID, typ: boolean}, nil
}

// verifyArenaHeadroomObservation enforces the observation contract: one Arena
// Place operand, one bool result, a known query mode, a resolved logical
// width, the proof identity, and no state, epoch or storage transition, no
// Reset epoch-advance fact and no dependency claim.
// Rules: rules/memory/arena.md — § 132(3), § 132(11); MD-153 § 8(1), § 8(4).
func verifyArenaHeadroomObservation(module *Module, op Operation, values map[ValueID]Value) error {
	f, b := op.Arena, op.Backing
	h := f.Headroom
	if h == nil || h.Query != "runtime-predicate" || !strings.HasPrefix(h.Proof, arenaHeadroomProofPrefix) {
		return fmt.Errorf("arena.has-reset-headroom requires its runtime-predicate query and proof identity")
	}
	switch h.LogicalEpochBits {
	case 8, 16, 32, 64:
	default:
		return fmt.Errorf("arena.has-reset-headroom requires a resolved logical epoch width, got %d", h.LogicalEpochBits)
	}
	if f.StateBefore == 0 || f.StateAfter != f.StateBefore || f.EpochBefore == 0 || f.EpochAfter != f.EpochBefore ||
		b.Transition != string(sema.BackingTransitionNone) || f.EpochAdvance != (ArenaEpochAdvanceFacts{}) || f.DependencyProof != "" {
		return fmt.Errorf("arena.has-reset-headroom observes without a state, epoch or storage transition")
	}
	if f.BackingKind == sema.ArenaBackingCallerSupplied {
		// P19-20: the caller-supplied domain is borrowed, without a loan or provider.
		if f.GrowthKind != sema.ArenaBackingCallerSupplied || b.Relation != string(sema.BackingRelationBorrowed) || f.RetainedBorrow != 0 || f.ProviderPlan != "" {
			return fmt.Errorf("arena.has-reset-headroom with caller-supplied backing observes a borrowed domain without a loan or provider")
		}
	} else if f.BackingKind == sema.ArenaBackingReceived {
		if f.GrowthKind != sema.ArenaBackingReceived || b.Relation != string(sema.BackingRelationOwned) || f.RetainedBorrow != 0 || f.ProviderPlan == "" {
			return fmt.Errorf("arena.has-reset-headroom of a received Arena observes an owning domain with its provider and no loan")
		}
	} else if f.BackingKind != "borrowed" && f.BackingKind != "owned" && f.BackingKind != "none" || f.GrowthKind != "fixed" && f.GrowthKind != "growable-nonrelocating" {
		return fmt.Errorf("arena.has-reset-headroom requires resolved backing and growth policies")
	} else if f.BackingKind == "owned" && (b.Relation != string(sema.BackingRelationOwned) || b.Authority != string(sema.ReclamationOwningValue) || f.RetainedBorrow != 0 || f.ProviderPlan == "") {
		return fmt.Errorf("arena.has-reset-headroom of owned backing observes an owning domain with its provider and no loan")
	}
	if len(op.Operands) != 1 || len(op.Results) != 1 || !typeHasKind(module.Types, op.Results[0].Type, TypeBool) {
		return fmt.Errorf("arena.has-reset-headroom reads one Arena Place and produces one bool")
	}
	if place, ok := placeType(module.Types, values[op.Operands[0]].Type); !ok || !typeHasKind(module.Types, place.Element, TypeArena) {
		return fmt.Errorf("arena.has-reset-headroom requires a Place of Arena")
	}
	return nil
}

// verifyArenaHeadroomProofs rejects a Reset whose proven-bounded advance cites
// a HasResetHeadroom proof that no observation establishes for the same
// domain at the Reset's epoch before it on every path: a forged proof, a proof
// of another domain and one crossing an intervening epoch advance all fail.
// Rules: rules/memory/arena.md — § 132(11); MD-153 § 8(7), T59.
func verifyArenaHeadroomProofs(fn *Function) error {
	type site struct {
		block BlockID
		index int
		op    Operation
	}
	var observations, resets []site
	for _, block := range fn.Blocks {
		for index, op := range block.Operations {
			switch {
			case op.Kind == OpArenaHasResetHeadroom && op.Arena != nil && op.Arena.Headroom != nil && op.Backing != nil:
				observations = append(observations, site{block.ID, index, op})
			case op.Kind == OpArenaReset && op.Arena != nil && strings.HasPrefix(op.Arena.EpochAdvance.Proof, arenaHeadroomProofPrefix):
				resets = append(resets, site{block.ID, index, op})
			}
		}
	}
	if len(resets) == 0 {
		return nil
	}
	blocks := map[BlockID]*Block{}
	preds := map[BlockID][]BlockID{}
	for _, block := range fn.Blocks {
		blocks[block.ID] = block
	}
	for _, block := range fn.Blocks {
		if n := len(block.Operations); n > 0 {
			for _, successor := range block.Operations[n-1].Successors {
				preds[successor.Block] = append(preds[successor.Block], block.ID)
			}
		}
	}
	dom := dominators(fn.Entry, blocks, preds)
	for _, reset := range resets {
		found := false
		for _, observation := range observations {
			if observation.op.Arena.Headroom.Proof != reset.op.Arena.EpochAdvance.Proof || reset.op.Backing == nil ||
				observation.op.Backing.Domain != reset.op.Backing.Domain || observation.op.Arena.EpochAfter != reset.op.Arena.EpochBefore {
				continue
			}
			if observation.block == reset.block && observation.index < reset.index || observation.block != reset.block && dom[reset.block][observation.block] {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("function %s: arena.reset cites headroom proof %q that no dominating observation of its domain and epoch establishes", fn.ID, reset.op.Arena.EpochAdvance.Proof)
		}
	}
	return nil
}
