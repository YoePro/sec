package semantic

import "sec/internal/sema"

// Owned positions of a heterogeneous type pack. Sema checks the template with
// one opaque pack, so a specialization registers each expanded position that
// needs destruction as what it is: one owned by-value parameter. A consuming
// whole-pack spread ends every registration when its call commits.
// Rules: rules/declarations/functions.md — § 38A(6)-(7);
// rules/compiler/monomorphization.md — §§ 11.2, 11.4;
// rules/memory/destruction.md — §§ 6.1, 9.2.

// packActionBase keeps the actions of pack positions apart from Sema's, which
// are numbered from one in source order.
const packActionBase = 1 << 30

// packCopyBase is the first action of a copied pack loop body.
const packCopyBase = packActionBase + 1<<20

// trackOwnedPackPositions registers the pack positions that need destruction,
// in position order and after the ordinary parameters.
// Rules: rules/declarations/functions.md — § 38A(6)(3).
func (fb *functionBuilder) trackOwnedPackPositions() error {
	spec := fb.specialization
	if spec == nil || spec.facts == nil || !fb.owner.lowersOwnership() {
		return nil
	}
	offset := len(fb.resolved.Parameters) - len(spec.facts.Types)
	first := len(fb.fn.Parameters) - len(spec.facts.Types)
	for position, mode := range spec.facts.Positions {
		parameter := fb.resolved.Parameters[offset+position]
		if mode.Mode != TypePackOwned || fb.owner.concreteTriviallyDestructible(parameter.Type) {
			continue
		}
		plan, ok := fb.cleanupPlan()
		if !ok {
			return fb.unsupported("owned type-pack position without a resolved cleanup plan", parameter.Token)
		}
		action := uint32(packActionBase + position)
		registration := sema.ResolvedOwnedCleanupRegistration{Action: sema.CleanupActionID(action), Scope: plan.Root,
			Invocation: plan.Invocation, Destruction: sema.ResolveDestructionPlans(parameter.Type)}
		value := fb.fn.Parameters[first+position].Value
		if err := fb.trackOwned(parameter.Token, registration, builtValue{id: value.ID, typ: value.Type}, parameter.Type); err != nil {
			return err
		}
		// The position has no source binding to look the action up by.
		delete(fb.trackedActions, registration.Binding)
		delete(fb.trackedScopes, registration.Binding)
		if fb.packActions == nil {
			fb.packActions = map[int]uint32{}
		}
		fb.packActions[position] = action
	}
	return nil
}

// movePackPosition moves an owned position into the argument of a consuming
// whole-pack spread; false means the position needs no cleanup and its value is
// passed as it is.
// Rules: rules/declarations/functions.md — § 38A(6)(2), (7)(3).
func (fb *functionBuilder) movePackPosition(position int, source builtValue, loc Location) (builtValue, bool) {
	action, tracked := fb.packActions[position]
	if !tracked {
		return source, false
	}
	moved := fb.deferredResult(Operation{Kind: OpOwnMove, Operands: []ValueID{source.id}, Ownership: &OwnershipFacts{}, Location: loc}, source.typ)
	fb.pendingArgumentCancels = append(fb.pendingArgumentCancels, Operation{Kind: OpCleanupCancel, Cleanup: &CleanupFacts{Action: action, Reason: "transferred"}, Location: loc})
	return moved, true
}

// movedValue is the value an own.move took id from, or id itself.
// Rules: rules/declarations/functions.md — § 38A(7)(3).
func movedValue(fn *Function, id ValueID) ValueID {
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpOwnMove && len(op.Results) == 1 && op.Results[0].ID == id {
				return op.Operands[0]
			}
		}
	}
	return id
}

// separatePackCleanup gives the registrations of one position's loop body their
// own actions: the body is built once per position, and every copy registers
// and ends its own locals and defers.
// Rules: rules/declarations/functions.md — § 38A(5)(7), (6)(4);
// rules/memory/destruction.md — §§ 6.1, 8.
func (fb *functionBuilder) separatePackCleanup(blocks []*Block) {
	renamed := map[uint32]uint32{}
	var visit func([]*Block, func(*Operation))
	visit = func(blocks []*Block, each func(*Operation)) {
		for _, block := range blocks {
			for index := range block.Operations {
				op := &block.Operations[index]
				if op.Cleanup != nil {
					each(op)
				}
				if op.Region != nil {
					visit(op.Region.Blocks, each)
				}
			}
		}
	}
	visit(blocks, func(op *Operation) {
		if op.Kind == OpCleanupTrackOwned || op.Kind == OpCleanupDeferRegister {
			renamed[op.Cleanup.Action] = packCopyBase + fb.packCopies
			fb.packCopies++
		}
	})
	visit(blocks, func(op *Operation) {
		if action, own := renamed[op.Cleanup.Action]; own {
			facts := *op.Cleanup
			facts.Action = action
			op.Cleanup = &facts
		}
	})
}
