package semantic

import (
	"fmt"
	"sec/internal/ast"
	"sec/internal/sema"
)

// buildMatchExpression lowers a resolved value-producing match into its result merge.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func (fb *functionBuilder) buildMatchExpression(expr *ast.MatchExpression, resultType TypeID) (builtValue, error) {
	return fb.buildResolvedMatch(expr, resultType, true)
}

// buildMatchStatement lowers a resolved statement match and its continuing exits.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func (fb *functionBuilder) buildMatchStatement(stmt *ast.MatchStatement) error {
	if stmt == nil || stmt.Match == nil {
		return fb.unsupported("empty match statement", stmt.Token)
	}
	_, err := fb.buildResolvedMatch(stmt.Match, 0, false)
	return err
}

// buildResolvedMatch builds source-ordered pattern, guard, payload and body edges from Sema; possibly empty subjects retain their one storage Place.
// Rules: rules/control-flow/flowcontrol_match.md §§4,11,17,23,34;
// rules/compiler/semantic_ir.md §§69–70.
func (fb *functionBuilder) buildResolvedMatch(expr *ast.MatchExpression, resultType TypeID, valueContext bool) (builtValue, error) {
	plan, ok := fb.owner.matchPlanOf(expr)
	if !ok || !plan.Exhaustive || plan.ValueContext != valueContext {
		return builtValue{}, fb.unsupported("unresolved or non-exhaustive match", expr.Token)
	}
	var subjectStorage StorageID
	if plan.EmptyStateReachable {
		var resolved bool
		subjectStorage, resolved = fb.emptyStateStorage(expr.Subject)
		if !resolved {
			return builtValue{}, fb.unsupported("match over a possibly empty union without empty-state storage", expr.Token)
		}
	}
	// rules/errors/errorhandling.md — §27.2: an open-error arm tests the
	// concrete type first and then its variant like a closed channel's arm.
	arms := append([]sema.ResolvedMatchArm(nil), plan.Arms...)
	for index := range arms {
		if arms[index].PatternKind == sema.MatchPatternResultErrNarrowed {
			arms[index].PatternKind = sema.MatchPatternResultErrVariant
		}
	}
	plan.Arms = arms
	for _, arm := range plan.Arms {
		// MD-029: borrowing an error payload needs a Place through the Result
		// Err payload, which Semantic IR does not represent yet.
		if arm.PatternKind == sema.MatchPatternResultErrVariant {
			if arm.BindingAction == sema.MatchBindingBorrowShared || arm.BindingAction == sema.MatchBindingBorrowMutable {
				return builtValue{}, fb.unsupported("borrowed concrete error variant payload", expr.Token)
			}
			for _, field := range arm.FieldBindings {
				if field.Action != sema.MatchBindingCopyTrivial {
					return builtValue{}, fb.unsupported("ownership-sensitive concrete error variant field binding "+string(field.Action), expr.Token)
				}
			}
		}
	}
	switch plan.SubjectKind {
	case sema.MatchSubjectEnum, sema.MatchSubjectUnion, sema.MatchSubjectResult, sema.MatchSubjectOption:
	default:
		return builtValue{}, fb.unsupported("match subject kind "+string(plan.SubjectKind), expr.Token)
	}
	var subject builtValue
	var subjectPlace *matchSubjectPlace
	var err error
	placed, observed := false, false
	if subjectStorage != 0 {
		subject.typ, err = fb.owner.internType(plan.SubjectType)
		if err != nil {
			return builtValue{}, err
		}
	} else {
		subject, subjectPlace, placed, err = fb.buildBorrowedMatchSubject(expr, plan)
		if err != nil {
			return builtValue{}, err
		}
		if !placed {
			if observation, place, ok := fb.observeOwnedSubject(expr.Subject); ok {
				subject, subjectPlace, observed = observation, place, true
			} else if observation, place, ok, materializeErr := fb.materializeMatchSubject(expr, plan); materializeErr != nil {
				return builtValue{}, materializeErr
			} else if ok {
				subject, subjectPlace, observed = observation, place, true
			} else if subject, err = fb.buildExpr(expr.Subject, 0); err != nil {
				return builtValue{}, err
			}
		}
	}
	outerSubjectPlace := fb.matchSubjectPlace
	fb.matchSubjectPlace = nil
	if observed {
		fb.matchSubjectPlace = subjectPlace
	}
	defer func() { fb.matchSubjectPlace = outerSubjectPlace }()
	if carrier, enum := fb.enumCarrier(subject.typ); enum && subject.id != 0 && carrier != subject.typ {
		// A constrained named enum is matched as its carrier value, read once.
		subject = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{subject.id}, Location: location(expr.Token)}, carrier)
	}
	if subject.typ == 0 || valueContext && resultType == 0 {
		return builtValue{}, fb.unsupported("untyped match", expr.Token)
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	var merge *Block
	var parameter Value
	recordResultType := resultType
	if valueContext {
		merge = fb.newBlock()
		parameter = fb.newValue(resultType, OwnershipImmediate, location(expr.Token))
		merge.Parameters = []Value{parameter}
	} else {
		recordResultType, err = fb.owner.internType(sema.Type{Name: "void", Kind: sema.VoidType})
		if err != nil {
			return builtValue{}, err
		}
		if plan.CanContinue() {
			merge = fb.newBlock()
		}
	}
	matchID := fb.nextMatch
	fb.nextMatch++
	record := MatchRecord{
		ID: matchID, Subject: subject.id, SubjectType: subject.typ, ResultType: recordResultType,
		SubjectStorage: subjectStorage, ValueContext: valueContext, Exhaustive: true, MergeBlock: blockIDOrZero(merge, merge != nil), Location: location(expr.Token),
	}
	if proof := plan.ProvenActive; proof != nil {
		for index, variant := range plan.SubjectType.UnionVariants {
			if variant.Name == proof.Variant {
				record.ProvenActive = &MatchVariantProof{Variant: UnionVariantIndex(index), Binding: proof.Binding, Basis: string(proof.Basis), Location: location(proof.Source)}
			}
		}
	}

	for planIndex, armPlan := range plan.Arms {
		if armPlan.SourceIndex < 0 || armPlan.SourceIndex >= len(expr.Arms) {
			return builtValue{}, fmt.Errorf("resolved match arm source index is invalid")
		}
		arm := expr.Arms[armPlan.SourceIndex]
		patternBlock := fb.current
		if patternBlock == nil {
			return builtValue{}, fmt.Errorf("match pattern chain terminated before arm %d", armPlan.SourceIndex)
		}
		// Named fields of a stored subject are read or borrowed through its
		// payload Place on the proven variant path; flowcontrol_match.md § 15
		// leaves no named-field move to lower (P17-37).
		if observed && !storageFieldBindings(armPlan) {
			return builtValue{}, fb.unsupported("named-field or error-variant pattern on a mutable owned subject (P17-37)", arm.Token)
		}
		fb.errorArm = matchErrorArm{}
		if armPlan.PatternKind == sema.MatchPatternResultErrVariant {
			// The variant test block precedes the arm body in the layout.
			fb.errorArm.testBlock = fb.newBlock()
		}
		bodyBlock := fb.newBlock()
		matchedBlock := bodyBlock
		if armPlan.Guarded {
			matchedBlock = fb.newBlock()
		}
		needsNext := armPlan.PatternKind != sema.MatchPatternCatchAll || armPlan.Guarded
		var nextBlock *Block
		if needsNext {
			nextBlock = fb.newBlock()
		}
		var initialization *MatchInitializationCFG
		fb.variantGuard = 0
		if subjectStorage != 0 {
			subject, subjectPlace, observed, initialization, err = fb.emitEmptyAwareMatchPattern(expr, plan, armPlan, subjectStorage, matchedBlock, nextBlock, boolType, matchID, arm.Token)
			fb.matchSubjectPlace = nil
			if observed {
				fb.matchSubjectPlace = subjectPlace
			}
		} else {
			err = fb.emitMatchPattern(subject, plan, armPlan, matchedBlock, nextBlock, boolType, matchID, arm.Token)
		}
		if err != nil {
			return builtValue{}, err
		}

		fb.current = matchedBlock
		var payload builtValue
		var hasPayload bool
		if armPlan.BindingAction == sema.MatchBindingBorrowShared || armPlan.BindingAction == sema.MatchBindingBorrowMutable {
			payload, hasPayload, err = fb.lowerPayloadBorrow(expr.Subject, subject, subjectPlace, arm, armPlan, fb.variantGuard)
		} else {
			// A guarded arm commits a move only once its guard holds.
			guardedMove := armPlan.Guarded && armPlan.BindingAction == sema.MatchBindingMove && fb.owner.lowersOwnership()
			guardedCopy := armPlan.Guarded && armPlan.BindingAction == sema.MatchBindingCopyTrivial && !observed && fb.owner.lowersOwnership() &&
				isFreshOwner(expr.Subject) && !fb.owner.triviallyDestructible(plan.SubjectType)
			switch {
			case guardedMove || guardedCopy:
				if payload, err = fb.guardPayload(subject, subjectPlace, arm, armPlan, arm.Token); err == nil {
					hasPayload = true
				}
			case armPlan.BindingAction == sema.MatchBindingMove && fb.owner.lowersOwnership():
				err = fb.prepareOwnedPayload(expr.Subject, arm.Token)
				if err == nil && observed {
					payload, hasPayload, err = fb.storedMatchPayload(expr.Subject, subjectPlace.place, subject, armPlan, arm.Token)
				} else if err == nil {
					payload, hasPayload, err = fb.projectMatchPayload(subject, armPlan, matchID, arm.Token)
				}
			case observed:
				payload, hasPayload, err = fb.storedMatchPayload(expr.Subject, subjectPlace.place, subject, armPlan, arm.Token)
			case placed && subjectPlace.observed:
				payload, hasPayload, err = fb.borrowedSubjectPayloadCopy(subject, subjectPlace, armPlan, arm.Token)
			default:
				payload, hasPayload, err = fb.projectMatchPayload(subject, armPlan, matchID, arm.Token)
			}
		}
		if err != nil {
			return builtValue{}, err
		}
		restore, err := fb.bindMatchArm(arm, armPlan, payload, hasPayload)
		if err != nil {
			return builtValue{}, err
		}
		ownedScopes := len(fb.cleanupScopes)
		commitOwned := func() error {
			if registration, owned := fb.ownedCleanupMatchBindingOf(arm); owned && armPlan.BindingAction == sema.MatchBindingMove && fb.owner.lowersOwnership() {
				if fb.ownerInStorage(registration.Binding) {
					// A field moves out of the binding, so it keeps its state in storage.
					if err := fb.declareOwnedStorageAt(armPlan.BindingName, arm.Token, registration.Binding, registration, payload, armPlan.BindingType); err != nil {
						return err
					}
				} else if err := fb.trackOwned(arm.Token, registration, payload, armPlan.BindingType); err != nil {
					return err
				}
				fb.cleanupScopes = append(fb.cleanupScopes, registration.Scope)
			}
			return nil
		}
		if !armPlan.Guarded {
			if err := commitOwned(); err != nil {
				restore()
				return builtValue{}, err
			}
		}
		var fieldBorrows []builtValue
		if len(armPlan.FieldBindings) > 0 {
			restorePayload := restore
			fieldSubject := subject
			if armPlan.PatternKind == sema.MatchPatternResultErrVariant {
				fieldSubject = fb.errorArm.value
			}
			restoreFields, borrows, err := fb.bindMatchFields(expr.Subject, fieldSubject, subjectPlace, armPlan, matchID, arm.Token)
			if err != nil {
				restorePayload()
				return builtValue{}, err
			}
			fieldBorrows = borrows
			restore = func() {
				restoreFields()
				restorePayload()
			}
		}
		armBlocksFrom := len(fb.fn.Blocks)
		if armPlan.Guarded {
			guard, err := fb.buildExpr(arm.Guard, boolType)
			if err != nil {
				restore()
				return builtValue{}, err
			}
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: bodyBlock.ID}, {Block: nextBlock.ID}}, MatchID: matchID, MatchArmIndex: armPlan.SourceIndex, MatchStage: "guard", MatchPatternKind: string(armPlan.PatternKind), Location: location(arm.Token)})
		}
		fb.current = bodyBlock
		newBodyBlocksFrom := len(fb.fn.Blocks)
		outerArmDepth := fb.armTemporaryDepth
		fb.armTemporaryDepth = len(fb.armTemporaries)
		if armPlan.Guarded && armPlan.BindingAction == sema.MatchBindingMove && fb.owner.lowersOwnership() {
			// The selected arm now takes the payload and rebinds it as its owner.
			err = fb.prepareOwnedPayload(expr.Subject, arm.Token)
			if err == nil && observed {
				payload, hasPayload, err = fb.storedMatchPayload(expr.Subject, subjectPlace.place, subject, armPlan, arm.Token)
			} else if err == nil {
				payload, hasPayload, err = fb.projectMatchPayload(subject, armPlan, matchID, arm.Token)
			}
			if err == nil {
				err = fb.rebindMatchArm(armPlan, payload)
			}
			if err == nil {
				err = commitOwned()
			}
			if err != nil {
				restore()
				return builtValue{}, err
			}
		}
		err = fb.endFreshMatchSubject(expr.Subject, subject, plan, armPlan, arm.Token)
		if err == nil && valueContext {
			err = fb.buildMatchExpressionArm(arm, armPlan, merge, resultType, matchID)
		} else if err == nil {
			err = fb.buildMatchStatementArm(arm, armPlan, merge, matchID)
		}
		fb.cleanupScopes = fb.cleanupScopes[:ownedScopes]
		fb.armTemporaries = fb.armTemporaries[:fb.armTemporaryDepth]
		fb.armTemporaryDepth = outerArmDepth
		if err != nil {
			restore()
			return builtValue{}, err
		}
		fb.markMatchArmTerminators(append([]*Block{bodyBlock}, fb.fn.Blocks[newBodyBlocksFrom:]...), armPlan, matchID)
		if hasPayload && (armPlan.BindingAction == sema.MatchBindingBorrowShared || armPlan.BindingAction == sema.MatchBindingBorrowMutable) {
			armBlocks := append([]*Block{bodyBlock}, fb.fn.Blocks[armBlocksFrom:]...)
			if armPlan.Guarded {
				armBlocks = append(armBlocks, matchedBlock)
			}
			if err := fb.endPayloadBorrow(payload, armBlocks, location(arm.Token)); err != nil {
				restore()
				return builtValue{}, err
			}
		}
		if len(fieldBorrows) > 0 {
			armBlocks := append([]*Block{bodyBlock}, fb.fn.Blocks[armBlocksFrom:]...)
			if armPlan.Guarded {
				armBlocks = append(armBlocks, matchedBlock)
			}
			for _, borrowed := range fieldBorrows {
				if err := fb.endPayloadBorrow(borrowed, armBlocks, location(arm.Token)); err != nil {
					restore()
					return builtValue{}, err
				}
			}
		}
		restore()
		record.Arms = append(record.Arms, MatchArmRecord{
			Initialization: initialization, Subject: subject.id, SourceIndex: armPlan.SourceIndex, PatternKind: string(armPlan.PatternKind), PatternBlock: patternBlock.ID,
			GuardBlock: blockIDOrZero(matchedBlock, armPlan.Guarded), BodyBlock: bodyBlock.ID,
			VariantIndex: fb.matchArmVariantIndex(armPlan), EnumValue: cloneBigInt(armPlan.EnumNumericValue),
			Guarded: armPlan.Guarded, Flow: string(armPlan.Flow), Location: location(arm.Token),
			ProvenInactive: armPlan.ProvenInactive,
		})
		if nextBlock == nil {
			fb.current = nil
			break
		}
		// The next arm's test block was created before this arm's body, which
		// may have added blocks (checked arithmetic, guards, borrow ends).
		// Lay it out after them so arm provenance stays in source order.
		fb.moveBlockToEnd(nextBlock)
		fb.current = nextBlock
		if planIndex == len(plan.Arms)-1 {
			fb.emit(Operation{Kind: OpUnreachable, Synthesized: true, Reason: "exhaustive-match-fallthrough", MatchID: matchID, MatchArmIndex: armPlan.SourceIndex, MatchStage: "residual", MatchPatternKind: string(armPlan.PatternKind), Location: location(expr.Token)})
			fb.current = nil
		}
	}
	fb.fn.Matches = append(fb.fn.Matches, record)
	fb.current = merge
	if !valueContext {
		return builtValue{}, nil
	}
	return builtValue{id: parameter.ID, typ: resultType}, nil
}
