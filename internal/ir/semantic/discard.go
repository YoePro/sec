package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildDiscard lowers `discard expression` and `discard binding` to one
// explicit discard.value: the expression is evaluated, and the consumed value
// (or the binding's storage) is recorded with its trivial-destruction
// classification. A fresh value that needs destruction lowers to own.discard with
// its plan, a whole owned binding also ends its registration, and a stored
// field ends through its field Place.
//
// Rules:
//   - rules/control-flow/discard.md — §§ 3, 5, 9, 36
func (fb *functionBuilder) buildDiscard(stmt *ast.DiscardStatement) error {
	loc := location(stmt.Token)
	if plan, resolved := fb.owner.analyzer.ResolvedDiscardConvergenceOf(stmt); resolved && plan.Consumption == sema.DiscardConsumeNever {
		return nil
	}
	if stmt.Name != nil {
		fact, ok := fb.owner.analyzer.ResolvedBindingOf(stmt.Name)
		if !ok {
			// The receiver's own field, named without `self`, is an ordinary read.
			if _, implicit := fb.owner.analyzer.ResolvedImplicitReceiverOf(stmt.Name); implicit {
				if typ, typed := fb.owner.analyzer.ResolvedTypeOf(stmt.Name); typed && fb.owner.triviallyDestructible(typ) {
					return fb.discardExpression(stmt.Name, DiscardExplicit, stmt.Token)
				}
			}
			return fb.unsupported("discard of an unresolved binding", stmt.Token)
		}
		if !fb.owner.triviallyDestructible(fact.Type) {
			return fb.discardOwnedBinding(stmt, fact, loc)
		}
		bind, ok := fb.bindings[fact.ID]
		if !ok {
			return fb.unsupported("discard of a binding without semantic storage", stmt.Token)
		}
		if bind.storage == 0 {
			value := builtValue{id: bind.value, typ: bind.typ}
			typ, _ := fb.owner.module.Types.Lookup(bind.typ)
			if boundedView(typ.Kind) && fb.references[value.id] == nil {
				// Result/pattern joins carry holder facts at each Sema-resolved
				// use, rather than on the joined SSA value (P15 §101; P19 §35).
				// Ending the holder needs those same facts; it reads no element.
				var err error
				value, _, err = fb.referenceHolder(stmt.Name)
				if err != nil {
					return err
				}
			}
			if handled, err := fb.discardSliceHolder(value, DiscardExplicit, stmt.Token); handled {
				return err
			}
		}
		op := Operation{Kind: OpDiscardValue, DiscardProvenance: DiscardExplicit, DiscardTrivial: true, Location: loc}
		if bind.storage != 0 {
			op.Storage = bind.storage
		} else {
			op.Operands = []ValueID{bind.value}
		}
		fb.emit(op)
		return nil
	}
	if stmt.Value == nil {
		return fb.unsupported("empty discard", stmt.Token)
	}
	if member, ok := stmt.Value.(*ast.MemberExpression); ok {
		if handled, err := fb.discardOwnedField(stmt, member, loc); handled {
			return err
		}
	}
	return fb.discardExpression(stmt.Value, DiscardExplicit, stmt.Token)
}

// discardOwnedField ends a stored field that needs destruction through its field
// Place: an available field moves out and is destroyed once by its own plan, a
// field owned on some paths is destroyed in place where owned, and an already
// unavailable one is a no-op. The owner stays registered and its cleanup skips
// the ended field, as after a field move (discard.md §§ 26, 35; destruction.md § 12).
func (fb *functionBuilder) discardOwnedField(stmt *ast.DiscardStatement, member *ast.MemberExpression, loc Location) (bool, error) {
	typ, typed := fb.owner.analyzer.ResolvedTypeOf(member)
	convergence, resolved := fb.owner.analyzer.ResolvedDiscardConvergenceOf(stmt)
	if !typed || !resolved || fb.owner.triviallyDestructible(typ) || !fb.owner.lowersOwnership() {
		return false, nil
	}
	root, chain := memberRoot(member)
	if root == nil {
		return true, fb.unsupported("P17 discard of a field of a computed owner", member.Token)
	}
	owned, stored := fb.ownedStorageOf(root)
	if !stored {
		return true, fb.unsupported("P17 discard of a field of an owner without storage", member.Token)
	}
	if convergence.Consumption == sema.DiscardConsumeNever {
		return true, nil
	}
	planID, err := fb.owner.importDestructionPlans(sema.ResolveDestructionPlans(typ), typ)
	if err != nil {
		return true, err
	}
	place, err := fb.storedFieldPlace(owned, root, chain)
	if err != nil {
		return true, err
	}
	if convergence.Consumption == sema.DiscardConsumeIfAvailable || len(convergence.Moved) != 0 {
		return true, fb.discardInPlace(convergence, typ, place, planID, loc)
	}
	element, _ := fb.owner.module.Types.Lookup(place.typ)
	value := fb.result(Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{place.id}, Ownership: &OwnershipFacts{}, Location: loc}, element.Element)
	fb.emit(Operation{Kind: OpOwnDiscard, Operands: []ValueID{value.id}, Ownership: &OwnershipFacts{DiscardOrigin: "explicit", DestructionPlan: planID}, Location: loc})
	return true, nil
}

// discardInPlace destroys what a Place still owns, where it stands: all of it
// where only some paths hold the value, and the remaining fields of a value that
// lost some before.
// Rules: rules/control-flow/discard.md — §§ 5(5), 26; rules/memory/destruction.md — § 12;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 12, 58.
func (fb *functionBuilder) discardInPlace(convergence sema.ResolvedDiscardConvergence, typ sema.Type, place builtValue, planID string, loc Location) error {
	facts := &OwnershipFacts{Cause: "cleanup", DestructionPlan: planID, IfOwned: convergence.Consumption == sema.DiscardConsumeIfAvailable || convergence.MovedConditional}
	if !facts.IfOwned {
		skipped, err := fieldPaths(typ, convergence.Moved)
		if err != nil {
			return fmt.Errorf("discard of an incomplete owner: %w", err)
		}
		facts.Skipped = skipped
	}
	fb.emit(Operation{Kind: OpOwnDestroyPlace, DiscardProvenance: DiscardExplicit, Operands: []ValueID{place.id}, Ownership: facts, Location: loc})
	return nil
}

// discardExpression evaluates expr and consumes its value, including a
// statement-match arm result before its arm cleanup and continuation.
// Rules: rules/control-flow/discard.md §§9-10,36;
// rules/control-flow/flowcontrol_match.md §19(2)-(6).
func (fb *functionBuilder) discardExpression(expr ast.Expression, provenance DiscardProvenance, token lexer.Token) error {
	typ, ok := fb.owner.analyzer.ResolvedTypeOf(expr)
	if !ok {
		return fb.unsupported("discard of an untyped expression", token)
	}
	if !fb.owner.triviallyDestructible(typ) {
		return fb.discardFreshOwned(expr, typ, provenance, token)
	}
	value, err := fb.buildExpr(expr, 0)
	if err != nil {
		return err
	}
	if handled, err := fb.discardSliceHolder(value, provenance, token); handled {
		return err
	}
	fb.emit(Operation{Kind: OpDiscardValue, Operands: []ValueID{value.id}, DiscardProvenance: provenance, DiscardTrivial: true, Location: location(token)})
	return nil
}

// discardOwnedBinding ends a whole tracked owned binding: the value is destroyed once
// through its plan and the registration cancelled. An already unavailable binding is
// a legal no-op. A binding moved on only some paths needs path-exact state.
// Rules: rules/control-flow/discard.md — §§5,7; rules/memory/destruction.md — §§6.1,12.
func (fb *functionBuilder) discardOwnedBinding(stmt *ast.DiscardStatement, fact sema.ResolvedBinding, loc Location) error {
	if !fb.owner.lowersOwnership() {
		return fb.unsupported("discard of a binding that needs destruction", stmt.Token)
	}
	convergence, resolved := fb.owner.analyzer.ResolvedDiscardConvergenceOf(stmt)
	if !resolved || convergence.After != sema.DiscardSourceUnavailable {
		return fb.unsupported("discard without validated convergence facts", stmt.Token)
	}
	switch convergence.Consumption {
	case sema.DiscardConsumeNever:
		return nil
	case sema.DiscardConsumeAlways, sema.DiscardConsumeIfAvailable:
	default:
		return fb.unsupported("discard of an unresolved source state", stmt.Token)
	}
	conditional := convergence.Consumption == sema.DiscardConsumeIfAvailable
	action, tracked := fb.trackedActions[fact.ID]
	if !tracked {
		return fb.unsupported("discard of an owned value without a tracked registration", stmt.Token)
	}
	planID, err := fb.owner.importDestructionPlans(sema.ResolveDestructionPlans(fact.Type), fact.Type)
	if err != nil {
		return err
	}
	var value builtValue
	if owned, stored := fb.ownedStorages[fact.ID]; stored && (conditional || len(convergence.Moved) != 0) {
		// Nothing can move out of a Place that may hold nothing, so it ends in place.
		if err := fb.discardInPlace(convergence, fact.Type, fb.ownedStoragePlace(owned, stmt.Token), planID, loc); err != nil {
			return err
		}
		fb.emitAll(fb.ownedCancels(fact.ID, action, "discarded", conditional, loc))
		return nil
	} else if stored {
		place := fb.ownedStoragePlace(owned, stmt.Token)
		value = fb.result(Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{place.id}, Ownership: &OwnershipFacts{}, Location: loc}, owned.typ)
	} else if bound, known := fb.bindings[fact.ID]; known && bound.storage == 0 {
		value = builtValue{id: bound.value, typ: bound.typ}
	} else {
		return fb.unsupported("discard of a binding without semantic storage", stmt.Token)
	}
	fb.emit(Operation{Kind: OpOwnDiscard, Operands: []ValueID{value.id}, Ownership: &OwnershipFacts{DiscardOrigin: "explicit", DestructionPlan: planID, IfOwned: conditional}, Location: loc})
	fb.emitAll(fb.ownedCancels(fact.ID, action, "discarded", conditional, loc))
	return nil
}

// discardFreshOwned destroys a call or try result, a struct or array literal or a
// block expression result nothing else owns, once, through its type-level plan; the literal's operands are
// prepared, and moved sources cancelled, before it is destroyed
// (rules/control-flow/discard.md §§ 5, 9, aggregate temporary discard; dialect v13 § 11).
func (fb *functionBuilder) discardFreshOwned(expr ast.Expression, typ sema.Type, provenance DiscardProvenance, token lexer.Token) error {
	call := callsForValue(expr)
	_, tried := expr.(*ast.TryExpression)
	_, literal := expr.(*ast.StructLiteral)
	_, array := expr.(*ast.ArrayLiteral)
	// A block expression's result is a fresh value its result edges
	// transferred into the merge parameter (grammar.md § 67A(6)).
	_, block := expr.(*ast.BlockExpression)
	if !call && !tried && !literal && !array && !block || !fb.owner.lowersOwnership() {
		return fb.unsupported(fmt.Sprintf("discard of %s, which needs destruction", typ.Name), token)
	}
	planID, err := fb.owner.importDestructionPlans(sema.ResolveDestructionPlans(typ), typ)
	if err != nil {
		return err
	}
	value, err := fb.buildExpr(expr, 0)
	if err != nil {
		return err
	}
	origin := string(provenance)
	fb.emit(Operation{Kind: OpOwnDiscard, Operands: []ValueID{value.id}, Ownership: &OwnershipFacts{DiscardOrigin: origin, DestructionPlan: planID}, Location: location(token)})
	return nil
}

// discardSliceHolder ends a constructed non-owning slice holder through P15's
// marker. An immediately discarded try result retains its original Ok-unwrap
// facts through sole incoming SSA edges. It does not copy/destroy elements or
// discard the backing storage.
// Rules: rules/compiler/semantic_ir.md — §126.5,21;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§42,63.
func (fb *functionBuilder) discardSliceHolder(value builtValue, provenance DiscardProvenance, token lexer.Token) (bool, error) {
	typ, _ := fb.owner.module.Types.Lookup(value.typ)
	if !boundedView(typ.Kind) {
		return false, nil
	}
	facts := fb.references[value.id]
	if facts == nil {
		facts = fb.discardedSliceReference(value.id, map[ValueID]bool{})
	}
	if facts == nil {
		return true, fmt.Errorf("discarded slice holder has no reference facts")
	}
	// Discarding a holder ends the authority it alone holds only after every
	// derived dependency has ended (borrowing.md §§ 8.2(1), 35.2(3)): with a
	// derived reborrow or copy alive, the holder ends with it, not here.
	for id, derived := range fb.references {
		if id != value.id && derived != nil && derived.SourceBorrow == facts.Borrow && derived.Borrow != facts.Borrow {
			return true, nil
		}
	}
	fb.emit(Operation{Kind: OpReferenceEndBorrow, DiscardProvenance: provenance, Operands: []ValueID{value.id}, Reference: cloneReferenceMetadata(facts), Location: location(token)})
	return true, nil
}

// verifyDiscardValue validates the terminal operand shape, provenance and trivial
// classification; non-trivial destruction uses the specialized own.* operations.
// Rules: rules/control-flow/discard.md §36; rules/compiler/semantic_ir.md §39.
func verifyDiscardValue(op Operation, storages map[StorageID]Storage) error {
	if !op.DiscardProvenance.Valid() {
		return fmt.Errorf("invalid discard provenance %q", op.DiscardProvenance)
	}
	if !op.DiscardTrivial {
		return fmt.Errorf("discard.value requires trivial destruction; use a resolved ownership destruction plan")
	}
	if len(op.Results) != 0 || len(op.Successors) != 0 {
		return fmt.Errorf("discard.value has no results or successors")
	}
	if op.Storage != 0 {
		if len(op.Operands) != 0 || storages[op.Storage].ID == 0 {
			return fmt.Errorf("invalid discard.value of storage")
		}
		return nil
	}
	if len(op.Operands) != 1 {
		return fmt.Errorf("discard.value consumes exactly one value")
	}
	return nil
}
