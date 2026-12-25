package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// analyzeMatchArmBody establishes payload bindings, borrow/move authority and
// isolated branch state before checking a guard and arm body. Binding names
// and borrow keywords retain distinct source provenance for navigation.
// Rules: rules/control-flow/flowcontrol_match.md — Payload bindings, Guards;
// rules/control-flow/flowcontrol_match.md — §19(2)-(6);
// rules/memory/borrowing.md — §§8,33(3); rules/concurrency/atomics.md — §44(4–5).
func (a *Analyzer) analyzeMatchArmBody(arm *ast.MatchArm, info matchPatternInfo) (result Type, branch branchAnalysis) {
	delete(a.matchArmFlows, arm)
	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousMoved := a.moved
	previousMoveReasons := a.availabilityStates
	previousClosedResources := a.closedResources
	previousBorrows := a.borrows
	previousLocalRefContainers := a.localRefContainers
	previousArenaGenerations := a.arenaGenerations
	a.symbols = previousSymbols.child()
	a.constInts = copyConstInts(previousConstInts)
	a.assigned = copyAssigned(previousAssigned)
	a.moved = copyMoved(previousMoved)
	a.availabilityStates = copyAvailabilityStates(previousMoveReasons)
	a.closedResources = copyResourceLifecycleStates(previousClosedResources)
	// The arm's proven Err state discharges only this branch's carrier
	// obligation, even if its body later calls code that ends state proofs.
	// Rules: rules/concurrency/tasks.md §4(5); ownership.md §§20–21.
	a.recordResolvedCreationLifecycles()
	a.borrows = copyBorrows(previousBorrows)
	a.localRefContainers = copyLocalRefContainers(previousLocalRefContainers)
	a.arenaGenerations = copyArenaGenerations(previousArenaGenerations)
	if info.InitializesSubject != "" {
		a.assigned[info.InitializesSubject] = true
	}
	// MD-135: the Err arm of a match over a transactional insertion is its
	// failure edge, where the reserved source is still owned (collections.md § 6.7A(5)).
	if transaction := a.matchTransactionSource; transaction != nil && info.Kind == "Err" {
		a.markPlaceAvailable(*transaction)
	}
	previousTransaction := a.matchTransactionSource
	a.matchTransactionSource = nil
	defer func() { a.matchTransactionSource = previousTransaction }()
	spawnSubject := a.matchSpawnSubject
	a.matchSpawnSubject = nil
	defer func() { a.matchSpawnSubject = spawnSubject }()
	if spawnSubject != nil && info.Kind == "Err" {
		// MD-128: failed creation releases the borrows the child would have held.
		a.dropBorrowsHeldBy(spawnBorrowHolder(spawnSubject))
	}
	if info.PayloadMoves && info.PayloadPlace.Root != "" {
		switch {
		case a.rejectCustomFreePartialMove(info.PayloadPlace, info.PayloadToken):
		case !info.PayloadPlace.PartialMoveSafe:
			a.reportUnionPayloadMoveStorage(info)
		default:
			if _, _, _, unavailable := a.unavailablePlace(info.PayloadPlace); !unavailable && !a.checkBorrowedMovePlace(info.PayloadPlace, info.PayloadToken) {
				a.markPlaceUnavailable(info.PayloadPlace, info.PayloadToken, "moved")
			}
		}
	}
	if info.BindingName != "" {
		// Bind the payload at its own name token. Using the arm/variant token
		// would overwrite the variant's core declaration with a local symbol.
		// Rules: rules/control-flow/flowcontrol_match.md — Payload bindings;
		// rules/concurrency/atomics.md — §44(4–5).
		bindingToken := info.PayloadToken
		if bindingToken.Line == 0 {
			bindingToken = arm.Token
		}
		if a.defineSymbol(info.BindingName, info.BindingType, false, bindingToken) {
			if info.PayloadToken.Line > 0 {
				a.patternBindings = append(a.patternBindings, bindingToken)
			}
			a.bindMutexPayloadAcquisition(info.BindingName, info.PayloadPlace.Root)
			if info.PayloadToken.Line > 0 && info.PayloadToken.Column > 0 {
				a.bindDefinition(info.PayloadToken, bindingToken)
			}
			a.assigned[info.BindingName] = true
			a.clearRootPlaceState(info.BindingName)
			if spawnSubject != nil && info.Kind == "Ok" {
				a.bindSpawnBorrows(info.BindingName, spawnSubject)
			}
			delete(a.constInts, info.BindingName)
			if info.PayloadBorrow && info.PayloadPlace.Root != "" && info.BindingType.Kind != InvalidType {
				borrowToken := info.PayloadBorrowToken
				if borrowToken.Line == 0 {
					borrowToken = info.PayloadToken
				}
				if !a.checkBorrowCreationPlace(info.PayloadPlace, info.PayloadBorrowMutable, borrowToken) {
					kind := sharedBorrow
					if info.PayloadBorrowMutable {
						kind = mutableBorrow
					}
					a.borrows[info.PayloadPlace.Root] = append(a.borrows[info.PayloadPlace.Root], borrowRecord{
						Root: info.PayloadPlace.Root, Place: info.PayloadPlace, Holder: info.BindingName,
						Kind: kind, Token: borrowToken,
					})
					a.localRefContainers[info.BindingName] = localReferenceOrigin{
						Name: info.BindingType.ReferenceOriginName, Token: info.BindingType.ReferenceOriginToken,
						Local: info.BindingType.ReferenceOriginLocal, MatchScoped: true,
						Place: clonePlace(info.PayloadPlace), HasPlace: true,
					}
					// package 15 § 99: publish the payload borrow's plan for
					// Semantic IR, keyed by the ref pattern node.
					a.recordReferencePlan(info.PayloadNode, info.PayloadPlace, info.PayloadBorrowMutable, false, info.PayloadToken)
				}
			}
		}
	}
	if identifier, ok := info.PayloadNode.(*ast.Identifier); ok && !info.PayloadBorrow {
		a.recordBindingTransfer(identifier, info.BindingName, info.PayloadPlace, info.BindingType)
	}
	a.defineMatchFieldBindings(info)
	a.bindPayloadReferences(info)
	defer a.enterOwnedMatchBinding(arm, info)()
	defer func() {
		a.symbols = previousSymbols
		a.restoreConstInts(previousConstInts)
		a.assigned = previousAssigned
		a.moved = previousMoved
		a.availabilityStates = previousMoveReasons
		a.closedResources = previousClosedResources
		a.borrows = previousBorrows
		a.localRefContainers = previousLocalRefContainers
		a.arenaGenerations = previousArenaGenerations
	}()
	valueContext := a.matchArmValueContext
	defer func() {
		a.recordMatchArmFlow(arm, valueContext)
		branch.continues = a.matchArmFlows[arm].CanContinue()
	}()

	if arm.Guard != nil {
		guardType, _ := a.inferExpression(arm.Guard)
		if guardType.Kind != InvalidType && guardType.Kind != BoolType {
			a.addErrorAtToken(expressionToken(arm.Guard), "match guard must be bool, got %s", typeDisplayName(guardType))
		}
		a.rejectGuardConsumedBindings(info)
	}

	if arm.ReturnBody != nil {
		a.analyzeReturnStatement(a.currentFunctionName, a.currentFunctionReturn, arm.ReturnBody)
		// A match arm's `return` leaves the invocation like a return statement
		// and runs function cleanup (destruction.md § 6.2).
		if a.inFunctionBody && a.currentTest == nil && !a.inDeferBlock {
			a.recordCleanupReturn(arm.ReturnBody)
		}
		return Type{Kind: InvalidType}, a.finalizeMatchBranch(info, branchAnalysis{assigned: copyAssigned(a.assigned), moved: copyMoved(a.moved), availabilityStates: copyAvailabilityStates(a.availabilityStates), closedResources: copyResourceLifecycleStates(a.closedResources), borrows: copyBorrows(a.borrows), localRefContainers: copyLocalRefContainers(a.localRefContainers), arenaGenerations: copyArenaGenerations(a.arenaGenerations), referenceOrigins: captureReferenceOrigins(a.symbols), continues: false})
	}
	if arm.BlockBody != nil {
		armType := Type{Kind: InvalidType}
		if a.matchArmValueContext && a.blockCanFallThrough(arm.BlockBody) {
			armType = a.analyzeMatchArmBlockValue(arm)
		} else {
			a.analyzeBlockStatements(arm.BlockBody)
		}
		return armType, a.finalizeMatchBranch(info, branchAnalysis{
			assigned:           copyAssigned(a.assigned),
			moved:              copyMoved(a.moved),
			availabilityStates: copyAvailabilityStates(a.availabilityStates),
			closedResources:    copyResourceLifecycleStates(a.closedResources),
			borrows:            copyBorrows(a.borrows),
			localRefContainers: copyLocalRefContainers(a.localRefContainers),
			arenaGenerations:   copyArenaGenerations(a.arenaGenerations),
			referenceOrigins:   captureReferenceOrigins(a.symbols),
			continues:          a.blockCanFallThrough(arm.BlockBody),
		})
	}
	if arm.Body == nil {
		return Type{Kind: InvalidType}, a.finalizeMatchBranch(info, branchAnalysis{assigned: copyAssigned(a.assigned), moved: copyMoved(a.moved), availabilityStates: copyAvailabilityStates(a.availabilityStates), closedResources: copyResourceLifecycleStates(a.closedResources), borrows: copyBorrows(a.borrows), localRefContainers: copyLocalRefContainers(a.localRefContainers), arenaGenerations: copyArenaGenerations(a.arenaGenerations), referenceOrigins: captureReferenceOrigins(a.symbols), continues: true})
	}
	var bodyType Type
	if !a.matchArmValueContext {
		bodyType = a.analyzeExpressionStatement(&ast.ExpressionStatement{
			Token: expressionToken(arm.Body), Expression: arm.Body,
		})
	} else {
		a.constructionOwnershipDepth++
		bodyType, _ = a.inferMatchArmResult(arm.Body)
		a.recordArmValueOrigin(arm, arm.Body, bodyType)
		a.constructionOwnershipDepth--
		ownershipValid := true
		if a.terminalReturnDepth > 0 {
			ownershipValid = !a.validateTerminalReturnConstruction(arm.Body)
		} else {
			ownershipValid = a.validateOwningConstructionSource(arm.Body, TransferSiteBranch)
		}
		if ownershipValid {
			a.markMoveSource(arm.Body)
		}
	}
	return bodyType, a.finalizeMatchBranch(info, branchAnalysis{assigned: copyAssigned(a.assigned), moved: copyMoved(a.moved), availabilityStates: copyAvailabilityStates(a.availabilityStates), closedResources: copyResourceLifecycleStates(a.closedResources), borrows: copyBorrows(a.borrows), localRefContainers: copyLocalRefContainers(a.localRefContainers), arenaGenerations: copyArenaGenerations(a.arenaGenerations), referenceOrigins: captureReferenceOrigins(a.symbols), continues: true})
}

// rejectGuardConsumedBindings rejects a guard that consumes a payload or
// field binding of its arm: the guard runs before the arm is selected, so a
// false guard must leave the subject, its payload and residual ownership
// intact for the following arms.
// Rules: rules/control-flow/flowcontrol_match.md — Guards;
// rules/corrections/applied/md029-md042-md102-pattern-reachability-some-correction-20261028.md — § 17 (M029-12).
func (a *Analyzer) rejectGuardConsumedBindings(info matchPatternInfo) {
	names := []string{}
	if info.BindingName != "" {
		names = append(names, info.BindingName)
	}
	for _, field := range info.FieldBindings {
		names = append(names, field.Name)
	}
	for _, name := range names {
		if token, moved := a.moved[name]; moved {
			a.addErrorAtTokenWithMetadata(token, diagnostics.GuardConsumesBinding, "A false guard must preserve the value for later arms. Inspect or borrow the binding here and move it only inside the selected arm body.", "match guard must not consume %s before the arm is selected; inspect or borrow it in the guard and move it in the arm body", name)
		}
	}
}

// analyzeMatchArmBlockValue analyzes a continuing arm block of a match
// expression: its statements run in the arm scope and its final expression,
// analyzed while the block's locals are still live, is the arm result. A block
// whose continuing path ends without a value expression, or with a void one,
// is rejected (flowcontrol_match.md § 21 "Continuing paths").
func (a *Analyzer) analyzeMatchArmBlockValue(arm *ast.MatchArm) Type {
	block := arm.BlockBody
	value, ok := tryHandlerBlockValue(block)
	if !ok {
		a.analyzeBlockStatements(block)
		a.addErrorAtToken(block.Token, "the continuing match arm block does not produce the match result; end it with a value expression")
		return Type{Kind: InvalidType}
	}
	prefix := &ast.BlockStatement{Token: block.Token, Tokens: block.Tokens, Statements: block.Statements[:len(block.Statements)-1]}
	armType := Type{Kind: InvalidType}
	a.analyzeBlockStatementsWithRecovery(block, func() {
		if len(prefix.Statements) > 0 && !a.blockCanFallThrough(prefix) {
			a.addErrorAtToken(expressionToken(value), "unreachable match arm value; the arm block already leaves control flow")
			return
		}
		// The arm result takes ownership like an expression arm does, before
		// the arm scope ends (§ 21 "Ownership of the final expression").
		a.constructionOwnershipDepth++
		typ, _ := a.inferMatchArmResult(value)
		a.recordArmValueOrigin(arm, value, typ)
		a.constructionOwnershipDepth--
		if typ.Kind == VoidType {
			a.addErrorAtToken(expressionToken(value), "the continuing match arm block does not produce the match result; its final expression is void")
			return
		}
		ownershipValid := true
		if a.terminalReturnDepth > 0 {
			ownershipValid = !a.validateTerminalReturnConstruction(value)
		} else {
			ownershipValid = a.validateOwningConstructionSource(value, TransferSiteBranch)
		}
		if ownershipValid {
			a.markMoveSource(value)
		}
		armType = typ
	})
	return armType
}

// inferMatchArmResult infers a continuing arm's result value. When the match
// is expected to produce a Result (it directly supplies a Result return or a
// typed initializer), the arm is analyzed against that Result, so `Ok(...)`
// and `Err(...)` arms construct it like a direct `return Ok(...)` does.
// Rules: rules/control-flow/flowcontrol_match.md — § 20(1)–(3);
// rules/errors/errorhandling.md — § 5 "Ok and Err";
// rules/corrections/applied/return-context-ownership-forwarding-correction-20260903.md — § 6.
func (a *Analyzer) inferMatchArmResult(value ast.Expression) (Type, expressionValue) {
	if a.matchArmExpectedResult.Kind == ResultType {
		return a.inferExpressionWithExpected(value, a.matchArmExpectedResult)
	}
	return a.inferExpression(value)
}
