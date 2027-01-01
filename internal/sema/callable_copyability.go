package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// callableCopyRestricted reports a reusable or consuming callable whose
// environment or named type forbids an implicit copy. A plain `-> fn` is
// move-only through its capability and is not meant here.
// Rules: rules/declarations/lambda-functions.md — §§ 27, 48.1, 48.2.
func callableCopyRestricted(typ Type) bool {
	return typ.Kind == FunctionType && (typ.FunctionEnvironmentMoveOnly || typ.ExplicitlyNonCopyable)
}

// callableCopyRestriction says why a function value may not be copied, apart
// from a `-> fn` capability, or returns an empty string.
// Rules: rules/declarations/lambda-functions.md — §§ 27, 48.1, 48.2.
func callableCopyRestriction(typ Type) string {
	switch {
	case typ.Kind != FunctionType:
		return ""
	case typ.ExplicitlyNonCopyable:
		return nonCopyableCause(typ)
	case typ.FunctionEnvironmentMoveOnly:
		return "its environment holds a `ref mut` capture or a value that can only be moved"
	}
	return ""
}

// callableCopyAdmitted reports that a function-typed destination keeps the
// value's copy restriction: a value that must not be copied never enters a
// type whose values may be.
// Rules: rules/declarations/lambda-functions.md — §§ 48.1, 48.2.
func callableCopyAdmitted(target, value Type) bool {
	return !callableCopyRestricted(value) || CopyClassificationOf(target) != CopyTrivial
}

// reportCallableCopyErasure explains a rejected function value whose only
// fault is that the destination's type may be copied and the value may not.
// Rules: rules/declarations/lambda-functions.md — § 48; rules/memory/copy_move.md — § 4.7.
func (a *Analyzer) reportCallableCopyErasure(at lexer.Token, target, value Type, expr ast.Expression, format string, args ...any) bool {
	if target.Kind != FunctionType || value.Kind != FunctionType || callableCopyAdmitted(target, value) {
		return false
	}
	free := value
	free.FunctionEnvironmentMoveOnly, free.ExplicitlyNonCopyable = false, false
	if !canInitialize(target, free, expr) && !a.canExplicitConvert(target, free) {
		return false
	}
	reason := callableCopyRestriction(value)
	a.addErrorAtTokenWithMetadata(at, diagnostics.CallableCopyErasure,
		"Values of "+typeDisplayName(target)+" may be copied, but this one may not: "+reason+". Keep the inferred type (`let f :<- value`), take it as a `-> fn`, or declare a type with @noCopy, such as `@noCopy type Action "+callableTypeDisplayName(anonymousCallable(target))+"`, and convert with `Action(<-value)`.",
		format+"; the value may not be copied", args...)
	return true
}

// anonymousCallable is the function type without the name that declared it.
// Rules: rules/types/types.md — Function types.
func anonymousCallable(typ Type) Type {
	typ.Named, typ.Name, typ.Module = false, "", ""
	return typ
}

// inferConversionOperand infers the operand of a call-form conversion. A
// function value converted to a named function type enters a new owned value,
// so its operand is a construction operand: a move-only one is marked `<-`.
// Rules: rules/declarations/lambda-functions.md — § 48.2; rules/memory/copy_move.md — §§ 10.1–10.4.
func (a *Analyzer) inferConversionOperand(call *ast.CallExpression, target Type) (Type, bool) {
	operand := call.Arguments[0]
	if target.Kind != FunctionType {
		typ, _ := a.inferExpression(operand)
		return typ, true
	}
	if a.returnedValue == ast.Expression(call) {
		// `return Action(closure)` gives the closure away like `return closure`.
		a.returnedValue = operand
		a.returnedLambda, _ = operand.(*ast.LambdaExpression)
	}
	if typ, selected := a.overloadedFunctionValue(operand, target); selected {
		return typ, typ.Kind != InvalidType
	}
	a.constructionOwnershipDepth++
	typ, _ := a.inferExpression(operand)
	a.constructionOwnershipDepth--
	if typ.Kind != FunctionType {
		return typ, true
	}
	return typ, a.validateOwningConstructionSource(operand, TransferSiteConstruction)
}

// recordBorrowKeepingConversion remembers an accepted call-form conversion
// whose result may hold what its operand borrows, such as a closure given a
// named function type. Calls never say by their spelling that they convert.
// Rules: rules/memory/lifetime_analysis.md — §§ 14, 28; rules/declarations/lambda-functions.md — §§ 24, 48.4.
func (a *Analyzer) recordBorrowKeepingConversion(call *ast.CallExpression, target Type) {
	if !mayHoldBorrow(target) {
		return
	}
	if a.borrowKeepingConversions == nil {
		a.borrowKeepingConversions = map[*ast.CallExpression]ast.Expression{}
	}
	operand := call.Arguments[0]
	a.borrowKeepingConversions[call] = operand
	if moved, explicit := explicitMoveArgument(operand); explicit {
		operand = moved.Right
	}
	// The converted value is the same callable with the same environment.
	if identity, known := a.callableIdentityForExpression(operand); known && target.Kind == FunctionType {
		a.resolvedCallableIdentities[call] = identity
	}
}

// convertedOperand is the value under every recorded call-form conversion
// around expr, or expr itself.
// Rules: rules/memory/lifetime_analysis.md — §§ 14, 28.
func (a *Analyzer) convertedOperand(expr ast.Expression) ast.Expression {
	for {
		operand, converted := a.borrowKeepingConversion(expr)
		if !converted {
			return expr
		}
		expr = operand
	}
}

// borrowKeepingConversion returns the operand of a recorded call-form
// conversion, whose borrows are the borrows of the converted value.
// Rules: rules/memory/lifetime_analysis.md — §§ 14, 28.
func (a *Analyzer) borrowKeepingConversion(expr ast.Expression) (ast.Expression, bool) {
	call, isCall := expr.(*ast.CallExpression)
	if !isCall {
		return nil, false
	}
	operand, converted := a.borrowKeepingConversions[call]
	return operand, converted
}

// joinedCallableType is the type of a value that is one of two function values
// of the same signature: it needs the authority of the more demanding one and
// may be copied only when both may. Order never matters.
// Rules: rules/declarations/lambda-functions.md — §§ 10–11, 48.1;
// rules/memory/copy_move.md — § 12.1.
func joinedCallableType(left, right Type) (Type, bool) {
	if left.Kind != FunctionType || right.Kind != FunctionType || left.Named || right.Named {
		return Type{}, false
	}
	joined := left
	if callableCapabilityRank(right.FunctionCapability) > callableCapabilityRank(left.FunctionCapability) {
		joined = right
	}
	joined.FunctionEnvironmentMoveOnly = left.FunctionEnvironmentMoveOnly || right.FunctionEnvironmentMoveOnly
	for _, side := range []Type{left, right} {
		side.FunctionCapability = joined.FunctionCapability
		side.FunctionEnvironmentMoveOnly = joined.FunctionEnvironmentMoveOnly
		if !sameFunctionType(joined, side) {
			return Type{}, false
		}
	}
	return joined, true
}
