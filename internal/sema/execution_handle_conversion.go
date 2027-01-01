package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// inferExecutionHandleConversion converts only identical canonical owning
// carriers. Ordinary construction ownership validates explicit or terminal
// transfer and commits it only after conversion compatibility is established.
// A conversion keeps the existing execution and its known lifecycle state.
// Rules: rules/types/types.md §22.1(9)–(13); rules/memory/copy_move.md §10.5;
// applied MD-166 correction §§2(2–6),3(2).
func (a *Analyzer) inferExecutionHandleConversion(call *ast.CallExpression, target Type) (Type, expressionValue) {
	delete(a.resolvedNamedConversions, call)
	invalid := func() (Type, expressionValue) {
		return Type{Kind: InvalidType}, expressionValue{Display: call.String()}
	}
	operand := call.Arguments[0]
	a.constructionOwnershipDepth++
	source, _ := a.inferExpression(operand)
	a.constructionOwnershipDepth--
	if source.Kind == InvalidType {
		return invalid()
	}
	targetCarrier, targetOK := executionHandleCarrier(target)
	sourceCarrier, sourceOK := executionHandleCarrier(source)
	if !targetOK || !sourceOK || !sameConcreteType(targetCarrier, sourceCarrier) || len(target.Contracts) != 0 {
		a.reportUnavailableConversion(call.Token, target, source)
		return invalid()
	}
	if !a.validateOwningConstructionSource(operand, TransferSiteConstruction) {
		return invalid()
	}
	lifecycle := resourceLifecycleState{}
	value := operand
	if moved, explicit := explicitMoveArgument(value); explicit {
		value = moved.Right
	}
	if inner, ok := value.(*ast.CallExpression); ok {
		if plan, known := a.resolvedNamedConversions[inner]; known {
			lifecycle = plan.handleLifecycle
		}
	}
	if place, reusable := a.resolvePlace(value); reusable {
		lifecycle = a.closedResources[place.String()]
		// A deferred join captures its existing binding. Giving away that binding
		// must not turn its future cleanup into a guarantee for another owner.
		if lifecycle.AtExit && !lifecycle.Current {
			a.addErrorAtTokenWithMetadataAndPrevious(expressionToken(operand), lifecycle.ExitAt, diagnostics.ImplicitMoveDisallowed,
				"Leave the handle in its registered cleanup binding, or resolve it before transferring ownership.",
				"cannot move %s while its join capability is required by registered defer", place.String())
			return invalid()
		}
		before := len(a.errors)
		a.rejectSpawnHandleEscape(place.Root, expressionToken(value))
		if len(a.errors) != before {
			return invalid()
		}
	}
	if !a.commitConstructionMove(operand, source) {
		return invalid()
	}
	a.expressionTypes[call] = target
	a.publishNamedConversion(call, ResolvedNamedConversion{SourceType: source, TargetType: target, handleLifecycle: lifecycle})
	return target, expressionValue{Display: call.String()}
}

// bindExecutionHandleConversion transfers known lifecycle state to a newly
// receiving Place. A discharged one-shot capability cannot be reactivated;
// an unresolved source never becomes resolved merely by changing its name.
// Rules: rules/types/types.md §22.1(10–13); applied MD-166 correction §3(2).
func (a *Analyzer) bindExecutionHandleConversion(holder string, value ast.Expression, replacement bool) {
	call, ok := value.(*ast.CallExpression)
	if !ok {
		return
	}
	plan, known := a.resolvedNamedConversions[call]
	if !known {
		return
	}
	if _, owning := executionHandleCarrier(plan.TargetType); !owning {
		return
	}
	if replacement {
		if symbol, ok := a.symbols.lookup(holder); ok && a.childLifecyclePending(symbol) {
			a.reportUnresolvedChildLifecycle(symbol)
		}
	}
	state := plan.handleLifecycle
	if symbol, ok := a.symbols.lookup(holder); ok {
		state.Binding = symbol.Token
	}
	a.closedResources[holder] = state
	// A fresh spawn wrapped in nominal conversions is still this binding's
	// child; retain its original borrow and Arena dependency producers.
	input := value
	for {
		converted, ok := input.(*ast.CallExpression)
		if !ok {
			break
		}
		conversion, known := a.resolvedNamedConversions[converted]
		if !known {
			break
		}
		if _, owning := executionHandleCarrier(conversion.TargetType); !owning {
			break
		}
		input = converted.Arguments[0]
		if moved, explicit := explicitMoveArgument(input); explicit {
			input = moved.Right
		}
	}
	a.bindSpawnArenaRetention(holder, input)
	if spawn := unwrapSpawn(input); spawn != nil {
		a.bindSpawnBorrows(holder, spawn)
	}
}
