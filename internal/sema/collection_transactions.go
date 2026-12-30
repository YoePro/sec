package sema

import (
	"sec/internal/ast"
)

// ResolvedCollectionTransaction is one compiler-known transactional insertion
// whose element input is a directly reserved reusable source (`<-place`). The
// source is committed only when the collection accepts the value: it is
// Unavailable on the success edge and Available on the operation's own
// failure edge. A fresh temporary has no source Place and no entry here.
// Rules: rules/collections/collections.md — § 6.7A(2)-(5); rules/memory/ownership.md — § 14.2 (MD-135).
type ResolvedCollectionTransaction struct {
	Source Place
	Move   *ast.PrefixExpression
}

// inferTransactionalAppend checks `values.Append(value)` on an owning dynamic
// array or a list under MD-135: the element is evaluated once; a `<-place` source is
// reserved and committed on acceptance (the success-edge state), a named
// move-only source without `<-` gets the existing missing-move diagnostic,
// and a temporary or a copyable value keeps its ordinary semantics.
// Rules: rules/collections/collections.md — §§ 6.7, 6.7A, 13.10 (MD-135 amendment); rules/memory/copy_move.md — §§ 8.2, 10.
func (a *Analyzer) inferTransactionalAppend(expr *ast.CallExpression, elementType Type, member CompilerKnownMember) (Type, expressionValue, bool) {
	return a.inferTransactionalInsertion(expr, 0, elementType, member, false)
}

// inferTransactionalInsertion checks the element argument at index of a
// compiler-known transactional insertion under MD-135. A `<-place` source is
// reserved: until the result is tested it is ConditionallyAvailable; after
// Append's success edge it is Unavailable; after the success edge of a boolean insertion (list.Insert, set.Add) it is only
// ConditionallyAvailable, because Ok(false) (an invalid position or a
// duplicate) does not accept the value and keeps it owned. The operation's own
// Err edge always sees it available (analyzeTransactionalTryHandler).
// Rules: rules/collections/collections.md — §§ 6.7A(2)–(6), 13.10, 15.3; rules/memory/ownership.md — §§ 20–21.
func (a *Analyzer) inferTransactionalInsertion(expr *ast.CallExpression, index int, elementType Type, member CompilerKnownMember, boolean bool) (Type, expressionValue, bool) {
	argument := expr.Arguments[index]
	move, explicit := explicitMoveArgument(argument)
	var valueType Type
	if explicit {
		valueType, _ = a.inferCallArgumentExpression(argument)
	} else {
		valueType, _ = a.inferExpressionWithExpected(argument, elementType)
	}
	if valueType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if a.rejectImplicitBorrow(elementType, valueType, explicitMoveSource(argument)) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if !a.canInitialize(elementType, valueType, explicitMoveSource(argument)) {
		a.addErrorAtToken(expressionToken(argument), "%s value must be %s, got %s", member.Name, typeDisplayName(elementType), typeDisplayName(valueType))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if !explicit {
		if place, reusable := a.resolvePlace(argument); reusable && requiresOwnershipTransfer(place.Type) {
			a.reportMissingPayloadMove(argument, place)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	}
	source := move.Right
	if !a.validateNamedOwnershipSource(ast.OwnershipMove, source, move.Token, false, false, TransferSiteArgument) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	place, ok := a.resolvePlace(source)
	if !ok || !a.markExplicitMoveSource(source) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	a.recordTransferPlan(source, place, TransferSiteArgument, TransferMove)
	// Until something tests the result, the source is gone only if the
	// collection accepted it. For a boolean insertion that holds on the
	// success edge too, since Ok(false) keeps the value owned (§ 6.7A(5)–(6)).
	accepted := "Ok"
	if boolean {
		accepted = "Ok(true)"
	}
	if state, ended := a.availabilityStates[place.String()]; ended {
		a.availabilityStates[place.String()] = unavailablePlaceState{Source: state.Source, Availability: availabilityConditional, Reasons: "moved into " + member.Name + " only when it returns " + accepted}
	}
	if !a.summaryPass {
		if a.collectionTransactions == nil {
			a.collectionTransactions = map[*ast.CallExpression]ResolvedCollectionTransaction{}
		}
		a.collectionTransactions[expr] = ResolvedCollectionTransaction{Source: clonePlace(place), Move: move}
	}
	if a.pendingCollectionTransactions == nil {
		a.pendingCollectionTransactions = map[*ast.CallExpression]Place{}
	}
	a.pendingCollectionTransactions[expr] = clonePlace(place)
	if boolean {
		if a.booleanTransactions == nil {
			a.booleanTransactions = map[*ast.CallExpression]bool{}
		}
		a.booleanTransactions[expr] = true
	}
	return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
}

// collectionTransactionSource returns the reserved source of a transactional
// insertion that is directly the operand of a try or match.
// Rules: rules/collections/collections.md — § 6.7A(5).
func (a *Analyzer) collectionTransactionSource(expr ast.Expression) (Place, bool) {
	call, ok := expr.(*ast.CallExpression)
	if !ok {
		return Place{}, false
	}
	place, ok := a.pendingCollectionTransactions[call]
	return place, ok
}

// acceptCollectionTransaction moves an Append's source on the success edge of
// the try or match that tests its result directly. The failure edge restores
// it (analyzeTransactionalTryHandler, matchTransactionSource).
// Rules: rules/collections/collections.md — § 6.7A(5).
func (a *Analyzer) acceptCollectionTransaction(expr ast.Expression) {
	place, transactional := a.collectionTransactionSource(expr)
	if !transactional || a.booleanTransactions[expr.(*ast.CallExpression)] {
		return
	}
	a.renameAvailabilityEnd(place.String(), "moved into Append")
}

// ResolvedCollectionTransactionOf publishes the reserved source of a
// transactional insertion for Semantic IR.
// Rules: rules/collections/collections.md — § 6.7A(7); rules/compiler/semantic_ir.md — § 127(MD-135).
func (a *Analyzer) ResolvedCollectionTransactionOf(call *ast.CallExpression) (ResolvedCollectionTransaction, bool) {
	if a == nil || call == nil {
		return ResolvedCollectionTransaction{}, false
	}
	transaction, ok := a.collectionTransactions[call]
	transaction.Source = clonePlace(transaction.Source)
	return transaction, ok
}

// analyzeTransactionalTryHandler analyzes one handler of `try insertion
// { ... }` on the insertion's own failure edge: the reserved source is
// available inside the handler; afterwards a continuing handler joins with
// the success edge (the source becomes conditionally available) and an
// exiting one leaves the success-edge state.
// Rules: rules/collections/collections.md — § 6.7A(5); rules/memory/ownership.md — §§ 20–21.
func (a *Analyzer) analyzeTransactionalTryHandler(place Place, analyze func() ResolvedTryHandlerFlow) ResolvedTryHandlerFlow {
	successStates := copyAvailabilityStates(a.availabilityStates)
	a.markPlaceAvailable(place)
	flow := analyze()
	if flow == TryHandlerReturns || flow == TryHandlerTerminates {
		a.availabilityStates = successStates
		return flow
	}
	a.availabilityStates = mergeContinuingMoveState(successStates,
		branchAnalysis{availabilityStates: successStates, continues: true},
		branchAnalysis{availabilityStates: a.availabilityStates, continues: true})
	return flow
}
