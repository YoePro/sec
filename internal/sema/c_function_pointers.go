package sema

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// foreignCallbackName is the callee spelling of the callback adapter.
const foreignCallbackName = "c::callback"

// isNullablePointerType reports the types whose values may be null: raw
// pointers and C function pointers. They share the unsafe null test and its
// path proofs.
// Rules: rules/platform/ffi.md — §§ 11, 24.
func isNullablePointerType(typ Type) bool {
	return typ.Kind == RawPtrType || typ.Kind == ForeignFunctionType
}

// foreignFunctionTypeName is the source spelling of a C function-pointer type.
// Rules: rules/platform/ffi.md — §§ 24, 26.
func foreignFunctionTypeName(typ Type) string {
	parameters := make([]string, 0, len(typ.FunctionParameterTypes)+1)
	for _, parameter := range typ.FunctionParameterTypes {
		parameters = append(parameters, typeDisplayName(parameter))
	}
	if typ.FunctionCVariadic {
		parameters = append(parameters, "...")
	}
	result := "void"
	if typ.FunctionReturnType != nil {
		result = typeDisplayName(*typ.FunctionReturnType)
	}
	return "c::fn(" + strings.Join(parameters, ", ") + ") " + result
}

// foreignFunctionTypeOf builds the C function-pointer type of one signature.
// Rules: rules/platform/ffi.md — § 24.
func foreignFunctionTypeOf(parameters []Type, result Type, variadic bool) Type {
	typ := Type{Kind: ForeignFunctionType, FunctionParameterTypes: parameters, FunctionReturnType: &result, FunctionCVariadic: variadic}
	typ.Name = foreignFunctionTypeName(typ)
	return typ
}

// CFunctionPointerType is the unnamed c::fn type with the signature of typ.
// Rules: rules/platform/ffi.md — § 24.
func CFunctionPointerType(typ Type) Type {
	if typ.Kind != ForeignFunctionType || typ.FunctionReturnType == nil {
		return typ
	}
	return foreignFunctionTypeOf(typ.FunctionParameterTypes, *typ.FunctionReturnType, typ.FunctionCVariadic)
}

// resolveForeignFunctionType resolves `c::fn(...) R` and checks that every
// position of its signature can cross the C ABI, exactly as for an
// `extern "C"` declaration.
// Rules: rules/platform/ffi.md — §§ 24, 26, 45–47, 52.
func (a *Analyzer) resolveForeignFunctionType(ref *ast.TypeReference) (Type, bool) {
	if ref.FunctionReturnType == nil {
		return Type{Kind: InvalidType}, false
	}
	ok := true
	check := func(typ Type, position foreignPosition, label string, at *ast.TypeReference) {
		verdict := a.foreignTypeLegality(typ, position)
		if typ.Kind == GenericType {
			verdict = illegalForeignType("a C signature has one concrete representation per position", "Name the concrete C type, or pass RawPtr[T].")
		}
		if verdict.legal {
			return
		}
		ok = false
		a.addErrorAtTokenWithMetadata(at.Token, diagnostics.IllegalForeignType, verdict.help,
			"c::fn type: %s has type %s, which cannot cross the C ABI boundary: %s", label, typeDisplayName(typ), verdict.reason)
	}
	parameters := make([]Type, 0, len(ref.FunctionParameterTypes))
	for index, parameterRef := range ref.FunctionParameterTypes {
		parameter, resolved := a.resolveType(parameterRef)
		if !resolved {
			ok = false
			continue
		}
		check(parameter, foreignParameterByValue, fmt.Sprintf("parameter %d", index+1), parameterRef)
		parameters = append(parameters, parameter)
	}
	result, resolved := a.resolveType(ref.FunctionReturnType)
	if !resolved {
		ok = false
	} else {
		check(result, foreignReturn, "return type", ref.FunctionReturnType)
	}
	if !ok {
		return Type{Kind: InvalidType}, false
	}
	typ := foreignFunctionTypeOf(parameters, result, ref.CVariadic != nil)
	typ.DeclarationToken = ref.Token
	return typ, true
}

// sameForeignFunctionType compares two C function-pointer types by their
// complete signature; a named wrapper is only ever the same as itself.
// Rules: rules/platform/ffi.md — § 24; rules/types/types.md — Type identity.
func sameForeignFunctionType(left, right Type) bool {
	if left.Kind != ForeignFunctionType || right.Kind != ForeignFunctionType ||
		left.FunctionCVariadic != right.FunctionCVariadic || len(left.FunctionParameterTypes) != len(right.FunctionParameterTypes) ||
		left.FunctionReturnType == nil || right.FunctionReturnType == nil {
		return false
	}
	for index := range left.FunctionParameterTypes {
		if !sameConcreteType(left.FunctionParameterTypes[index], right.FunctionParameterTypes[index]) {
			return false
		}
	}
	return sameConcreteType(*left.FunctionReturnType, *right.FunctionReturnType)
}

// inferForeignPointerCall checks a call through a C function pointer. The
// value may be null, so the call needs a proof that it is not, also inside
// unsafe: unsafe does not make a call through null valid. Arguments follow the
// C signature, including the extra arguments of a variadic one.
// Rules: rules/platform/ffi.md — §§ 24, 26, 27, 52; rules/memory/unsafe.md — § 8.
func (a *Analyzer) inferForeignPointerCall(expr *ast.CallExpression, typ Type) (Type, expressionValue) {
	invalid := func() (Type, expressionValue) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if len(expr.GenericArguments) != 0 {
		a.addErrorAtToken(expr.Token, "a C function pointer takes no generic arguments")
		return invalid()
	}
	if !a.provenNonNullForeignPointer(expr.Callee) {
		a.addErrorAtTokenWithMetadata(expressionToken(expr.Callee), diagnostics.ForeignFunctionPointerMayBeNull,
			"Bind the pointer to a name and call it where `is not null` is known, for example `unsafe { if callback is not null { callback(value) } }`. A pointer made by c::callback is never null.",
			"C function pointer %s may be null here; the call needs a proof that it is not", expr.Callee.String())
		return invalid()
	}
	native := typ
	native.Kind, native.Named = FunctionType, false
	function := callableParameterFunction(native, expr)
	function.Extern, function.ABI, function.CVariadic = true, "C", typ.FunctionCVariadic
	releaseNullContexts := a.bindNullArgumentContexts([]Function{function}, expr.Arguments)
	releaseDeferred := a.deferContextualArguments(expr.Arguments)
	defer releaseDeferred()
	types, arguments, prepared, spreads, ok := a.callArgumentTypes(expr.Arguments, false)
	releaseNullContexts()
	if !ok {
		return invalid()
	}
	fixed := len(function.Parameters)
	if len(arguments) < fixed || len(arguments) > fixed && !function.CVariadic {
		expected := fmt.Sprintf("%d", fixed)
		if function.CVariadic {
			expected = "at least " + expected
		}
		a.addErrorAtToken(expr.Token, "C function pointer expects %s arguments, got %d", expected, len(expr.Arguments))
		return invalid()
	}
	if function.CVariadic {
		if !a.authorizeUnsafe(UnsafeCallableCall, expr.Callee.String(), expr.Token, expr, nil) {
			a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.UnsafeCallRequiresContext, missingUnsafeHelp(UnsafeCallableCall, nil),
				"calling C variadic function pointer %s requires unsafe", expr.Callee.String())
			return invalid()
		}
		function, ok = a.acceptCVariadicArguments(function, arguments, types, spreads, true)
		if !ok {
			return invalid()
		}
	}
	if !a.typeDeferredContextualArguments(function, arguments, types) {
		return invalid()
	}
	for index, argument := range arguments {
		expected, actual := function.Parameters[index].Type, types[index]
		if actual.Kind == InvalidType {
			return invalid()
		}
		if !a.canInitialize(expected, actual, argument) {
			a.addTypeMismatchError(expressionToken(argument), expected, actual, argument, "argument %d must be %s, got %s", index+1, typeDisplayName(expected), typeDisplayName(actual))
			return invalid()
		}
	}
	if a.checkCompileTimeCallArgumentContracts(function, arguments) || !a.validateCallArgumentOwnership(function, arguments, prepared, expr) || !a.validateCallArgumentBorrows(function, arguments, prepared, expr) {
		return invalid()
	}
	a.recordFunctionValueCall(expr, typ)
	a.recordCallBoundaryEscapeFacts(function, arguments, prepared)
	a.recordCallReferencePlans(function, arguments, prepared)
	a.markMovedCallArguments(function, arguments, prepared, false)
	a.foreignPointerCalls[expr] = function
	return *typ.FunctionReturnType, expressionValue{Display: expr.String()}
}

// foreignPointerCallee returns the C function-pointer type of a call's callee
// expression: a binding, a stored field or the result of another expression.
// Rules: rules/platform/ffi.md — § 24.
func (a *Analyzer) foreignPointerCallee(expr *ast.CallExpression) (Type, bool) {
	switch callee := expr.Callee.(type) {
	case *ast.Identifier:
		symbol, ok := a.symbols.lookup(callee.Value)
		if !ok || dereferenceType(symbol.Type).Kind != ForeignFunctionType {
			return Type{}, false
		}
	case *ast.MemberExpression:
		if !a.foreignPointerField(callee) {
			return Type{}, false
		}
	case *ast.CallExpression:
		if !isForeignCallback(callee) {
			return Type{}, false
		}
	default:
		return Type{}, false
	}
	typ, _ := a.inferExpression(expr.Callee)
	typ = dereferenceType(typ)
	return typ, typ.Kind == ForeignFunctionType
}

// foreignPointerField reports a stored field of C function-pointer type.
// Rules: rules/platform/ffi.md — §§ 14, 24.
func (a *Analyzer) foreignPointerField(member *ast.MemberExpression) bool {
	place, ok := a.resolvePlace(member)
	return ok && dereferenceType(place.Type).Kind == ForeignFunctionType
}

// provenNonNullForeignPointer accepts the callback adapter's own value and a
// binding with a non-null proof on the current path.
// Rules: rules/platform/ffi.md — §§ 24, 25.
func (a *Analyzer) provenNonNullForeignPointer(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.CallExpression:
		return isForeignCallback(expr)
	case *ast.Identifier:
		_, proven := a.provenNonNullRawPointerBinding(expr.Value)
		return proven
	}
	return false
}

// isForeignCallback reports `c::callback(callable)`.
// Rules: rules/platform/ffi.md — §§ 25, 51.
func isForeignCallback(expr ast.Expression) bool {
	call, ok := expr.(*ast.CallExpression)
	if !ok {
		return false
	}
	callee, ok := call.Callee.(*ast.Identifier)
	return ok && callee.Value == foreignCallbackName && len(callee.ForeignSeparators) > 0
}

// ResolvedForeignCallback is one accepted callback adaptation: the callable
// whose body the foreign caller enters and the C function-pointer type of the
// result. A lambda has no declared function.
// Rules: rules/platform/ffi.md — § 25; rules/platform/abi.md — § 23.
type ResolvedForeignCallback struct {
	Function Function
	Lambda   *ast.LambdaExpression
	Type     Type
}

// inferForeignCallback checks `c::callback(callable)`. The callable must be
// known at compile time, because a C function pointer has no room for an
// environment, and its signature must be the C signature of the result.
// Rules: rules/platform/ffi.md — §§ 25, 41, 52, 53;
// rules/corrections/applied/md059-ffi-unsafe-callables-correction-20261016.md — §§ 4–6.
func (a *Analyzer) inferForeignCallback(expr *ast.CallExpression) (Type, expressionValue, bool) {
	if !isForeignCallback(expr) {
		return Type{}, expressionValue{}, false
	}
	display := expressionValue{Display: expr.String()}
	reject := func(at ast.Expression, help, format string, arguments ...any) (Type, expressionValue, bool) {
		a.addErrorAtTokenWithMetadata(expressionToken(at), diagnostics.InvalidForeignCallback, help, format, arguments...)
		return Type{Kind: InvalidType}, display, true
	}
	if len(expr.Arguments) != 1 || len(expr.GenericArguments) != 0 {
		return reject(expr, "Write c::callback(callable) with the function to adapt.", "c::callback takes one callable, got %d arguments", len(expr.Arguments))
	}
	argument := expr.Arguments[0]
	callable := a.foreignCallbackCallable(expr, argument)
	if callable.Kind == InvalidType {
		return Type{Kind: InvalidType}, display, true
	}
	if callable.Kind != FunctionType || callable.FunctionReturnType == nil {
		return reject(argument, "Pass a function name or a lambda without captures.", "c::callback adapts a Sec callable, got %s", typeDisplayName(callable))
	}
	if capability := normalizedCallableCapability(callable.FunctionCapability); capability != CallableShared {
		return reject(argument, "Only a plain `fn` without captures can be called any number of times without an environment. Use the C API's userdata pointer for state.",
			"%s cannot be adapted with c::callback in Sec 0.1", typeDisplayName(callable))
	}
	const environmentHelp = "A C function pointer carries no environment. Pass the state through the C API's userdata pointer and adapt a function or a lambda without captures."
	if containsCapturedLambdaExpression(argument) {
		return reject(argument, environmentHelp, "capturing callable cannot be adapted with c::callback in Sec 0.1")
	}
	result := ResolvedForeignCallback{}
	if !a.summaryPass {
		identity, known := a.callableIdentityForExpression(argument)
		if known && identity.HasEnvironment {
			return reject(argument, environmentHelp, "capturing callable cannot be adapted with c::callback in Sec 0.1")
		}
		result.Lambda, _ = argument.(*ast.LambdaExpression)
		if instance, specialized := a.functionValueInstances[argument]; specialized {
			result.Function = instance
		} else if known {
			result.Function, _ = a.functionOfBody(identity.Body)
		}
		if result.Lambda == nil && result.Function.Name == "" {
			return reject(argument, "Name the function directly, so that the compiler can see that it has no environment.",
				"c::callback needs a callable known at compile time; %s may carry an environment", argument.String())
		}
	}
	if callable.FunctionVariadic || result.Function.CVariadic {
		return reject(argument, "Adapt a function with a fixed parameter list.", "a variadic callable cannot be adapted with c::callback")
	}
	for index, parameter := range callable.FunctionParameterTypes {
		verdict := a.foreignTypeLegality(parameter, foreignParameterByValue)
		if parameter.Kind == ReferenceType {
			verdict = illegalForeignType("C code may pass any address, so the callback cannot receive a safe reference", "Take RawPtr[T] and validate it in the callback.")
		}
		if parameter.Kind == GenericType {
			verdict = illegalForeignType("a C signature has one concrete representation per position", "Adapt a function with concrete C types.")
		}
		if !verdict.legal {
			return reject(argument, verdict.help, "c::callback: parameter %d has type %s, which cannot cross the C ABI boundary: %s", index+1, typeDisplayName(parameter), verdict.reason)
		}
	}
	if verdict := a.foreignTypeLegality(*callable.FunctionReturnType, foreignReturn); !verdict.legal || callable.FunctionReturnType.Kind == GenericType {
		return reject(argument, verdict.help, "c::callback: the return type %s cannot cross the C ABI boundary: %s", typeDisplayName(*callable.FunctionReturnType), verdict.reason)
	}
	// A foreign caller supplies no Sec execution context.
	foreignCaller := callable
	foreignCaller.FunctionRequirements, foreignCaller.FunctionRequirementBody = []string{}, ""
	if !callableRequirementsPending(callable) && len(callable.FunctionRequirements) > 0 {
		return reject(argument, "Adapt a function without execution requirements.",
			"c::callback cannot adapt %s: a C caller does not provide %s", argument.String(), strings.Join(callable.FunctionRequirements, ", "))
	}
	a.recordCallableRequirementConversion(foreignCaller, callable, argument)
	result.Type = foreignFunctionTypeOf(append([]Type(nil), callable.FunctionParameterTypes...), *callable.FunctionReturnType, false)
	if wanted, ok := a.expectedExpressionTypes[expr]; ok && wanted.Named && sameForeignFunctionType(wanted, result.Type) {
		// A declared C function-pointer type names this very signature.
		result.Type = wanted
	}
	if !a.summaryPass {
		a.foreignCallbacks[expr] = result
	}
	return result.Type, display, true
}

// isForeignCallbackArgument reports an argument written c::callback(...).
// Rules: rules/platform/ffi.md — § 25.
func isForeignCallbackArgument(argument ast.Expression) bool {
	call, ok := argument.(*ast.CallExpression)
	return ok && isForeignCallback(call)
}

// foreignCallbackCallable types the adapted callable. A wanted C signature
// selects one overload of a function name, as a function type does.
// Rules: rules/platform/ffi.md — § 25; rules/declarations/functions.md — §§ 19, 37.
func (a *Analyzer) foreignCallbackCallable(expr *ast.CallExpression, argument ast.Expression) Type {
	wanted, expected := a.expectedExpressionTypes[expr]
	if _, functions := a.namedFunctionValues(argument); expected && wanted.Kind == ForeignFunctionType && len(functions) > 1 {
		for _, function := range functions {
			candidate := functionTypeFromFunction(function)
			if sameForeignFunctionType(CFunctionPointerType(wanted), foreignFunctionTypeOf(candidate.FunctionParameterTypes, *candidate.FunctionReturnType, false)) {
				if selected, ok := a.resolveFunctionValueInitializer(candidate, argument); ok {
					return selected
				}
			}
		}
	}
	typ, _ := a.inferExpression(argument)
	return typ
}

// functionOfBody finds the declared function, or the concrete specialization
// of a generic one, with one callable body.
// Rules: rules/analysis/closure_analysis.md — "Named functions";
// rules/compiler/monomorphization.md — §§ 6.4, 16.6.
func (a *Analyzer) functionOfBody(body CallableBodyID) (Function, bool) {
	for _, overloads := range a.functions {
		for _, function := range overloads {
			if callableBodyID(function) == body {
				return function, true
			}
		}
	}
	for _, instance := range a.genericFuncInstances {
		if instance.InstantiationIdentity != "" && callableBodyID(instance) == body {
			return instance, true
		}
	}
	return Function{}, false
}

// ForeignPointerCallOf returns the C function one accepted call through a C
// function pointer reaches, with one parameter for every argument.
// Rules: rules/platform/ffi.md — §§ 24, 27; rules/compiler/compiler_analysis.md — §18.
func (a *Analyzer) ForeignPointerCallOf(call *ast.CallExpression) (Function, bool) {
	if a == nil || call == nil {
		return Function{}, false
	}
	function, ok := a.foreignPointerCalls[call]
	function.Parameters = append([]FunctionParameter(nil), function.Parameters...)
	return function, ok
}

// ForeignCallbackOf returns the accepted adaptation of one c::callback call.
// Rules: rules/platform/ffi.md — § 25; rules/compiler/compiler_analysis.md — §18.
func (a *Analyzer) ForeignCallbackOf(call *ast.CallExpression) (ResolvedForeignCallback, bool) {
	if a == nil || call == nil {
		return ResolvedForeignCallback{}, false
	}
	callback, ok := a.foreignCallbacks[call]
	return callback, ok
}

// validateForeignCallbackContexts rejects every c::callback of a callable that
// needs an ambient allocation context, now that the call graph is complete: a
// C caller supplies none (owner decision 2026-12-22).
// Rules: rules/platform/ffi.md — § 25; rules/memory/allocation.md — §§ 6(4), 6(4a);
// rules/mlir/packages/sec-mlir-dialect_package25.md — § 21.
func (a *Analyzer) validateForeignCallbackContexts() {
	calls := make([]*ast.CallExpression, 0, len(a.foreignCallbacks))
	for call := range a.foreignCallbacks {
		calls = append(calls, call)
	}
	sort.Slice(calls, func(i, j int) bool {
		left, right := calls[i].Token, calls[j].Token
		if left.File != right.File {
			return left.File < right.File
		}
		return left.Line < right.Line || left.Line == right.Line && left.Column < right.Column
	})
	for _, call := range calls {
		callback := a.foreignCallbacks[call]
		required := false
		if callback.Function.Name != "" {
			required = a.RequiresAllocationContextOf(callback.Function)
		} else if callback.Lambda != nil {
			required = a.RequiresAllocationContextAt(callback.Lambda.Token)
		}
		if !required {
			continue
		}
		a.addErrorAtTokenWithMetadata(expressionToken(call.Arguments[0]), diagnostics.InvalidForeignCallback,
			"Allocate from an explicit Arena reached through the C API's userdata pointer, or move the allocating work out of the callback.",
			"c::callback cannot adapt %s: it needs an allocation context, and a C caller provides none", call.Arguments[0].String())
	}
}
