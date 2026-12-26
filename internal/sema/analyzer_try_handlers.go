package sema

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// tryHandlerBindingIdentifier preserves the real declaration of a whole-error
// or single variant-payload binding when the handler scope is recorded. MD-029
// payload nodes must not inherit the outer Err keyword as their declaration.
// Rules: rules/errors/errorhandling.md — §§15.3,20;
// rules/tooling/lsp.md — "Error patterns, inactive arms and `Some`".
func tryHandlerBindingIdentifier(handler *ast.TryHandler) *ast.Identifier {
	if handler == nil {
		return nil
	}
	if pattern := handler.ErrPattern; pattern != nil && pattern.ErrorPayload != nil && pattern.ErrorPayload.Binding != nil {
		return pattern.ErrorPayload.Binding.Name
	}
	switch pattern := handler.Pattern.(type) {
	case *ast.ErrExpression:
		identifier, _ := pattern.Value.(*ast.Identifier)
		return identifier
	default:
		return nil
	}
}

// analyzeTryHandlerGuard checks a handler's `where` condition in the arm scope
// where the pattern binding is already visible. The guard runs before the
// handler is selected, so it may inspect but must not consume the binding.
//
// Rules:
//   - rules/errors/errorhandling.md — §19 "Guards", §20 "Handler ownership and guards"
//   - rules/errors/errorhandling.md — §22 "Handler failures are outside the protected set"
func (a *Analyzer) analyzeTryHandlerGuard(handler *ast.TryHandler, bindingName string) {
	guardType, _ := a.inferExpression(handler.Guard)
	if guardType.Kind != InvalidType && guardType.Kind != BoolType {
		a.addErrorAtToken(expressionToken(handler.Guard), "try handler guard must be bool, got %s", typeDisplayName(guardType))
	}
	if bindingName == "" {
		return
	}
	if token, moved := a.moved[bindingName]; moved {
		a.addErrorAtTokenWithMetadata(token, diagnostics.GuardConsumesBinding, "A false guard must preserve the error for later handlers or propagation. Inspect or borrow the binding here and move it only inside the selected handler body.", "try handler guard must not consume %s before the handler is selected; inspect or borrow it in the guard and move it in the handler body", bindingName)
	}
}

// tryHandlerBlockValue returns the final expression statement of a handler
// block, which provides the recovery value in result position.
func tryHandlerBlockValue(block *ast.BlockStatement) (ast.Expression, bool) {
	if block == nil || len(block.Statements) == 0 {
		return nil, false
	}
	last := block.Statements[len(block.Statements)-1]
	statement, ok := last.(*ast.ExpressionStatement)
	if !ok || statement.Expression == nil {
		return nil, false
	}
	return statement.Expression, true
}

// analyzeTryHandlerBlockValue analyzes a handler block whose final expression
// is its recovery value: the preceding statements run in the handler scope and
// the final expression must be assignable to the try success type.
//
// Rules:
//   - rules/errors/errorhandling.md — §21 "Recovery values", §21.1 "Block handler result position"
func (a *Analyzer) analyzeTryHandlerBlockValue(handler *ast.TryHandler, value ast.Expression, successType Type) ResolvedTryHandlerFlow {
	block := handler.BlockBody
	prefix := &ast.BlockStatement{Token: block.Token, Tokens: block.Tokens, Statements: block.Statements[:len(block.Statements)-1]}
	flow := TryHandlerInvalidFlow
	a.analyzeBlockStatementsWithRecovery(block, func() {
		flow = a.analyzeTryHandlerRecoveryValue(prefix, value, successType)
	})
	return flow
}

// analyzeTryHandlerRecoveryValue checks the final value while prefix-local
// borrowed holders still retain their canonical backing origins.
// Rules: rules/errors/errorhandling.md — §21.1; rules/memory/borrowing.md — §5.5.
func (a *Analyzer) analyzeTryHandlerRecoveryValue(prefix *ast.BlockStatement, value ast.Expression, successType Type) ResolvedTryHandlerFlow {
	if len(prefix.Statements) > 0 && !a.blockCanFallThrough(prefix) {
		a.addErrorAtToken(expressionToken(value), "unreachable recovery value; the handler block already leaves control flow")
		if a.blockDefinitelyReturns(prefix) {
			return TryHandlerReturns
		}
		return TryHandlerTerminates
	}
	valueType, _ := a.inferExpressionWithExpected(value, successType)
	if valueType.Kind == InvalidType {
		return TryHandlerInvalidFlow
	}
	if a.rejectImplicitBorrow(successType, valueType, value) {
		return TryHandlerInvalidFlow
	}
	if !a.canInitialize(successType, valueType, value) {
		a.addErrorAtToken(expressionToken(value), "try handler must produce %s, got %s", typeDisplayName(successType), typeDisplayName(valueType))
		return TryHandlerInvalidFlow
	}
	a.rememberStringViewRecovery(value, valueType)
	return TryHandlerProducesValue
}

// rejectCarrierFamilyMismatch explains a match pattern from the wrong carrier
// family: Ok/Err against an Option subject or Some/None against a Result
// subject. Without it, None would bind as an ordinary catch-all name.
//
// Rules:
//   - rules/errors/errorhandling.md — §27.1 "Patterns are checked against the resolved subject type"
//   - rules/errors/errorhandling.md — §30 "Diagnostics must act as a mentor"
func (a *Analyzer) rejectCarrierFamilyMismatch(pattern ast.Expression, subjectType Type) bool {
	family, token := carrierPatternFamily(pattern)
	switch {
	case family == "Result" && subjectType.Kind == UnionType && subjectType.Name == "Option":
		a.addErrorAtToken(token, "Ok and Err patterns match Result values; %s uses Some(value) and None", typeDisplayName(subjectType))
		return true
	case family == "Option" && subjectType.Kind == ResultType:
		if _, shadowed := a.symbols.lookup("None"); shadowed {
			return false
		}
		a.addErrorAtToken(token, "Some and None patterns match Option values; %s uses Ok(value) and Err(error)", typeDisplayName(subjectType))
		return true
	}
	return false
}

// carrierPatternFamily names the carrier whose variant a pattern spells, if any.
func carrierPatternFamily(pattern ast.Expression) (string, lexer.Token) {
	switch pattern := pattern.(type) {
	case *ast.OkExpression:
		return "Result", pattern.Token
	case *ast.ErrExpression:
		return "Result", pattern.Token
	case *ast.Identifier:
		if pattern.Value == "None" {
			return "Option", pattern.Token
		}
	case *ast.CallExpression:
		if callee, ok := pattern.Callee.(*ast.Identifier); ok && callee.Value == "Some" {
			return "Option", callee.Token
		}
		if pattern.Function != nil && pattern.Function.Value == "Some" {
			return "Option", pattern.Function.Token
		}
	}
	return "", lexer.Token{}
}

// openErrorNarrowingPrefix marks a match-pattern variant key that names a
// concrete error variant narrowed from an open error channel.
const openErrorNarrowingPrefix = "error:"

// concreteErrorVariantPrefix marks a match-pattern variant key that selects
// one variant of a closed concrete error channel Result[T, ConcreteError].
const concreteErrorVariantPrefix = "error-variant:"

// analyzeMatchErrorNarrowing validates `Err(ErrorType.Variant)` in a match.
// On an open Result[T, error] channel the concrete-variant form narrows and
// never covers the open error domain, so an Err fallback is still required.
// On a concrete channel it selects one variant of the closed error type and
// participates in closed exhaustiveness (MD-008).
//
// Rules:
//   - rules/control-flow/flowcontrol_match.md — "Open error narrowing", "Concrete error variants"
//   - rules/errors/errorhandling.md — §27.2 "Matching Result[T, error]"
//   - rules/corrections/applied/match-errorhandling-correction-20260824.md — "Open-domain exhaustiveness"
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — § 9
func (a *Analyzer) analyzeMatchErrorNarrowing(member *ast.MemberExpression, errorType Type) (matchPatternInfo, bool) {
	if errorType.Kind != ErrorRootType {
		return a.analyzeMatchConcreteErrorVariant(member, errorType)
	}
	variantType, ok := a.inferMemberExpression(member)
	if !ok || variantType.Kind == InvalidType {
		return matchPatternInfo{}, false
	}
	if !variantType.ErrorAssignable {
		a.addErrorAtToken(member.Token, "Err(%s) must name a concrete error variant, got %s", member.String(), typeDisplayName(variantType))
		return matchPatternInfo{}, false
	}
	return matchPatternInfo{Variant: openErrorNarrowingPrefix + typeDisplayName(variantType) + "." + member.Property.Value}, true
}

// analyzeMatchConcreteErrorVariant resolves `Err(ConcreteError.Variant)` on a
// Result[T, ConcreteError] subject. The variant must belong to the subject's
// own closed error type. Enum error variants are keyed by their underlying
// value class, as ordinary enum match arms are; union error variants by name.
// A bare payload-carrying union variant selects the whole variant without
// binding its payload and reports the omitted-payload Information (MD-029).
//
// Rules:
//   - rules/control-flow/flowcontrol_match.md — §8(5), "Concrete error variants"
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 9.2–9.6, 9.11–9.13
func (a *Analyzer) analyzeMatchConcreteErrorVariant(member *ast.MemberExpression, errorType Type) (matchPatternInfo, bool) {
	if errorType.Kind != EnumType && errorType.Kind != UnionType {
		a.addNonConcreteErrorVariantDiagnostic(member.Token, errorType, "Err(%s) requires a closed concrete error type; %s has no variants to select, so bind the payload with Err(name)", member.String(), typeDisplayName(errorType))
		return matchPatternInfo{}, false
	}
	if errorType.Kind == UnionType {
		owner, ownerOK := typePathFromExpression(member.Object)
		variant, variantOK := lookupUnionVariant(errorType, member.Property.Value)
		if !ownerOK || a.resolveTypeName(owner) != errorType.Name || !variantOK {
			a.addErrorAtToken(expressionToken(member), "Err(%s) must name a variant of %s", member.String(), typeDisplayName(errorType))
			return matchPatternInfo{}, false
		}
		a.bindDefinition(member.Property.Token, variant.Token)
		if !a.checkMatchVariantDiscard(errorType, variant, "Err("+member.String()+")", member.Property.Token) {
			return matchPatternInfo{}, false
		}
		// MD-029: a bare variant selects a payload-carrying error variant
		// without binding its payload.
		if variant.Payload != nil || len(variant.PayloadFields) > 0 {
			a.reportOmittedPayloadPattern(member.Property.Token, errorType, variant)
		}
		return matchPatternInfo{Variant: concreteErrorVariantPrefix + variant.Name, EnumCaseName: typeDisplayName(errorType) + "." + variant.Name}, true
	}
	patternType, ok := a.inferMemberExpression(member)
	if !ok || patternType.Kind == InvalidType {
		return matchPatternInfo{}, false
	}
	if !sameConcreteType(patternType, errorType) {
		a.addErrorAtToken(expressionToken(member), "Err(%s) must name a variant of %s, got %s", member.String(), typeDisplayName(errorType), typeDisplayName(patternType))
		return matchPatternInfo{}, false
	}
	enumCase, exists := errorType.EnumConsts[member.Property.Value]
	key, keyed := enumValueClassKey(enumCase)
	if !exists || !keyed {
		return matchPatternInfo{}, false
	}
	return matchPatternInfo{Variant: concreteErrorVariantPrefix + key, EnumCaseName: typeDisplayName(errorType) + "." + enumCase.Name}, true
}

// isErrorVariantMatchKey reports whether a match-pattern variant key selects
// one concrete error variant, from an open or a concrete error channel.
func isErrorVariantMatchKey(variant string) bool {
	return strings.HasPrefix(variant, openErrorNarrowingPrefix) || strings.HasPrefix(variant, concreteErrorVariantPrefix)
}

// concreteErrorDomainCovered reports whether unguarded Err(ConcreteError.Variant)
// arms cover every value of a closed concrete error type.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 9.4–9.6
func concreteErrorDomainCovered(errorType Type, seenVariants map[string]bool) bool {
	switch errorType.Kind {
	case EnumType:
		seen := map[string]string{}
		for variant := range seenVariants {
			if key, ok := strings.CutPrefix(variant, concreteErrorVariantPrefix); ok {
				seen[key] = key
			}
		}
		return len(seen) > 0 && enumDomainCovered(errorType, seen)
	case UnionType:
		if len(errorType.UnionVariants) == 0 {
			return false
		}
		for _, variant := range errorType.UnionVariants {
			if !seenVariants[concreteErrorVariantPrefix+variant.Name] {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// missingConcreteErrorVariants lists the declared variants of a closed
// concrete error type that no unguarded arm covers, in declaration order.
func missingConcreteErrorVariants(errorType Type, seenVariants map[string]bool) []string {
	missing := []string{}
	switch errorType.Kind {
	case EnumType:
		for _, name := range errorType.EnumValues {
			enumCase, ok := errorType.EnumConsts[name]
			key, keyed := enumValueClassKey(enumCase)
			if ok && keyed && !seenVariants[concreteErrorVariantPrefix+key] {
				missing = append(missing, "Err("+typeDisplayName(errorType)+"."+name+")")
			}
		}
	case UnionType:
		for _, variant := range errorType.UnionVariants {
			if !seenVariants[concreteErrorVariantPrefix+variant.Name] {
				missing = append(missing, "Err("+typeDisplayName(errorType)+"."+variant.Name+")")
			}
		}
	}
	return missing
}

// concreteErrorVariantCount returns the number of selectable variants of a
// closed concrete error type.
func concreteErrorVariantCount(errorType Type) int {
	switch errorType.Kind {
	case EnumType:
		return len(errorType.EnumValues)
	case UnionType:
		return len(errorType.UnionVariants)
	default:
		return 0
	}
}

// analyzeTryHandlerBodyInPosition analyzes one handler of expr knowing
// whether the try is in value position. Only a value-position try needs a
// recovery value from a handler that continues; a try used as a statement
// discards its success value, so its handlers may complete normally exactly
// as for void success, and an expression handler's value is discarded.
//
// Rules:
//   - rules/errors/errorhandling.md — §21 "Recovery values" (value position), §21.2 "void success"
//   - rules/control-flow/discard.md — § 4 implicit call-result discard
func (a *Analyzer) analyzeTryHandlerBodyInPosition(expr *ast.TryExpression, handler *ast.TryHandler, successType Type, errorType Type, bindingName string) ResolvedTryHandlerFlow {
	previous := a.tryHandlerValueRequired
	a.tryHandlerValueRequired = !a.statementTries[expr]
	defer func() { a.tryHandlerValueRequired = previous }()
	// Handlers nested inside this body belong to their own try and are never
	// captured as branches of an enclosing try assignment.
	capture, previousOrigins := a.tryAssignmentHandlers, a.tryHandlerOrigins
	a.tryAssignmentHandlers, a.tryHandlerOrigins = nil, nil
	defer func() { a.tryAssignmentHandlers, a.tryHandlerOrigins = capture, previousOrigins }()
	// MD-135: a handler of a transactional insertion runs on its failure
	// edge, where the reserved source is still owned (collections.md § 6.7A(5)).
	if place, transactional := a.collectionTransactionSource(expr.Expression); transactional && capture == nil {
		return a.analyzeTransactionalTryHandler(place, func() ResolvedTryHandlerFlow {
			return a.analyzeTryHandlerBody(handler, successType, errorType, bindingName)
		})
	}
	if capture == nil {
		return a.analyzeTryHandlerBody(handler, successType, errorType, bindingName)
	}
	return capture.analyze(a, func() ResolvedTryHandlerFlow {
		return a.analyzeTryHandlerBody(handler, successType, errorType, bindingName)
	})
}

// tryHandlerRecoveryValueHelp explains how a value-position handler can
// satisfy its protected operation's success type.
//
// Rules:
//   - rules/errors/errorhandling.md — § 21 "Recovery values", § 21.1, § 30
func tryHandlerRecoveryValueHelp(successType Type) string {
	name := typeDisplayName(successType)
	return fmt.Sprintf("The try is used as a %s value, so every path through this handler must end with return, propagate the failure, terminate (for example panic or testing.Fail), or end with a final expression of type %s as the recovery value. Use the try as a statement if the result is not needed.", name, name)
}

// analyzeTryHandlerBody validates handler recovery and non-continuing paths
// using compiler-resolved branch and match facts rather than syntax alone.
// Rules: rules/errors/errorhandling.md — §§15,21–22;
// rules/concurrency/tasks.md — §§17,22 path-sensitive one-shot join;
// rules/control-flow/flowcontrol_match.md — §23 "Return and termination analysis".
func (a *Analyzer) analyzeTryHandlerBody(handler *ast.TryHandler, successType Type, errorType Type, bindingName string) (flow ResolvedTryHandlerFlow) {
	// rules/errors/errorhandling.md §22: guards and handler bodies are
	// outside the protected set of this try.
	a.tryHandlerDepth++
	defer func() { a.tryHandlerDepth-- }()
	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousClosedResources := copyResourceLifecycleStates(a.closedResources)
	// rules/errors/errorhandling.md section 15: handler bindings are local to
	// one handler arm. Preserve any shadowed outer Place state and remove every
	// move/discard marker created for the handler binding when the arm ends.
	previousBindingMoved := rootPlaceMovedState(a.moved, bindingName)
	previousBindingMoveReasons := rootPlaceReasonState(a.availabilityStates, bindingName)
	a.symbols = previousSymbols.child()
	a.constInts = copyConstInts(previousConstInts)
	if bindingName != "" {
		clearRootPlaceStateMaps(a.moved, a.availabilityStates, bindingName)
		bindingIdentifier := tryHandlerBindingIdentifier(handler)
		bindingToken := handler.Token
		if bindingIdentifier != nil {
			bindingToken = bindingIdentifier.Token
			a.recordDefinition(bindingToken)
			a.recordBinding(bindingToken, BindingLocal, bindingName, errorType, false)
			a.patternBindings = append(a.patternBindings, bindingToken)
		}
		// The binding is a local of the handler, like a match payload binding.
		a.symbols.set(bindingName, Symbol{Name: bindingName, Type: errorType, Mutable: false, Token: bindingToken, Storage: StorageOriginAutomatic, Local: a.inFunctionBody, ScopeDepth: a.scopeDepth})
		delete(a.constInts, bindingName)
		// The handler binds the failed operation's error, a fresh value.
		a.recordBindingTransfer(bindingIdentifier, bindingName, Place{}, errorType)
		if bindingIdentifier != nil {
			if a.tryHandlerBindingNodes == nil {
				a.tryHandlerBindingNodes = map[*ast.TryHandler]*ast.Identifier{}
			}
			a.tryHandlerBindingNodes[handler] = bindingIdentifier
		}
		defer a.enterOwnedHandlerBinding(handler, bindingName, errorType, bindingToken)()
	}
	// MD-029 shallow field bindings are local to this handler like the
	// whole-error binding (rules/errors/errorhandling.md § 15.3).
	if fields := a.tryHandlerFields[handler]; len(fields) > 0 {
		a.defineMatchFieldBindings(matchPatternInfo{FieldBindings: fields})
	}
	defer func() {
		if a.tryHandlerOrigins != nil {
			*a.tryHandlerOrigins = captureReferenceOrigins(a.symbols)
		}
		if bindingName != "" {
			clearRootPlaceStateMaps(a.moved, a.availabilityStates, bindingName)
			for place, token := range previousBindingMoved {
				a.moved[place] = token
			}
			for place, reason := range previousBindingMoveReasons {
				a.availabilityStates[place] = reason
			}
		}
		a.symbols = previousSymbols
		// A handler that returns or terminates never reaches the join, so
		// its writes cannot invalidate constants after the try; a value-
		// producing handler keeps only the constants it left unchanged.
		if flow == TryHandlerReturns || flow == TryHandlerTerminates {
			a.constInts = previousConstInts
			// These paths cannot reach the successful continuation or a later
			// handler. Keep their join evidence for cleanup/diagnostics while
			// analyzing the body, then restore the incoming lifecycle state.
			a.closedResources = previousClosedResources
		} else {
			a.restoreConstInts(previousConstInts)
		}
	}()

	if handler.Guard != nil {
		a.analyzeTryHandlerGuard(handler, bindingName)
	}

	if handler.ReturnBody != nil {
		a.analyzeReturnStatement(a.currentFunctionName, a.currentFunctionReturn, handler.ReturnBody)
		// A handler arm's `return` leaves the invocation like a return
		// statement and runs function cleanup (destruction.md § 6.2).
		if a.inFunctionBody && a.currentTest == nil {
			a.recordCleanupReturn(handler.ReturnBody)
		}
		return TryHandlerReturns
	}

	valueRequired := successType.Kind != VoidType && a.tryHandlerValueRequired
	if handler.BlockBody != nil && valueRequired {
		if value, ok := tryHandlerBlockValue(handler.BlockBody); ok {
			return a.analyzeTryHandlerBlockValue(handler, value, successType)
		}
	}

	if handler.BlockBody != nil {
		a.analyzeBlockStatements(handler.BlockBody)
		if !valueRequired {
			if a.blockCanFallThrough(handler.BlockBody) {
				return TryHandlerProducesValue
			}
			if a.blockDefinitelyReturns(handler.BlockBody) {
				return TryHandlerReturns
			}
			return TryHandlerTerminates
		}
		if a.blockCanFallThrough(handler.BlockBody) {
			a.addErrorAtTokenWithMetadata(handler.Token, diagnostics.TryHandlerMissingRecoveryValue, tryHandlerRecoveryValueHelp(successType), "try handler must return, propagate, terminate or produce %s", typeDisplayName(successType))
			return TryHandlerInvalidFlow
		}
		if a.blockDefinitelyReturns(handler.BlockBody) {
			return TryHandlerReturns
		}
		return TryHandlerTerminates
	}

	if handler.Body == nil {
		a.addErrorAtTokenWithMetadata(handler.Token, diagnostics.TryHandlerMissingRecoveryValue, tryHandlerRecoveryValueHelp(successType), "try handler must return, propagate, terminate or produce %s", typeDisplayName(successType))
		return TryHandlerInvalidFlow
	}

	bodyType, _ := a.inferExpression(handler.Body)
	if bodyType.Kind == InvalidType {
		return TryHandlerInvalidFlow
	}
	if valueRequired && a.rejectImplicitBorrow(successType, bodyType, handler.Body) {
		return TryHandlerInvalidFlow
	}
	if valueRequired && !a.canInitialize(successType, bodyType, handler.Body) {
		a.addErrorAtToken(expressionToken(handler.Body), "try handler must produce %s, got %s", typeDisplayName(successType), typeDisplayName(bodyType))
	}
	if valueRequired {
		a.rememberStringViewRecovery(handler.Body, bodyType)
	}
	return TryHandlerProducesValue
}

// analyzeTryErrHandlerPattern implements Result error patterns. Err(_) is an
// exhaustive catch-all but may discard its error payload only when the payload
// type has no unresolved lifecycle obligation.
//
// Rules:
//   - rules/errors/errorhandling.md — §17 "Err(_) and explicit error acknowledgement"
//   - rules/control-flow/discard.md — "Recursive discardability"
//   - rules/control-flow/flowcontrol_match.md — Result error patterns
//   - rules/corrections/applied/correction20-20260823.md — Err(_) discard
func (a *Analyzer) analyzeTryErrHandlerPattern(errPattern *ast.ErrExpression, errorType Type) (kind string, bindingName string, variantName string, bindingType Type, ok bool) {
	switch pattern := errPattern.Value.(type) {
	case *ast.Identifier:
		if pattern.Value == "_" {
			if a.tryFailureSet != nil {
				for _, member := range a.tryFailureSet.members {
					if !isDiscardableType(member) {
						a.addErrorAtTokenWithMetadata(pattern.Token, diagnostics.NonDiscardableValue,
							"Bind the error and resolve its task or thread obligation instead of using Err(_).",
							"Err(_) cannot ignore %s because it may contain an unresolved lifecycle handle", typeDisplayName(member))
					}
				}
				return "Err", "_", "", errorType, true
			}
			if !a.isDiscardable(errorType) {
				a.addErrorAtTokenWithMetadata(pattern.Token, diagnostics.NonDiscardableValue,
					"Bind the error and resolve its task or thread obligation instead of using Err(_).",
					"Err(_) cannot ignore %s because it may contain an unresolved lifecycle handle", a.nonDiscardableSubject(errorType))
			}
			return "Err", "_", "", errorType, true
		}
		if enumHasValue(errorType, pattern.Value) {
			return "Err", "", pattern.Value, errorType, true
		}
		// A rejected heterogeneous binding still acts as the catch-all it was
		// written as, so the residual and body analysis report no cascades.
		a.rejectHeterogeneousErrorBinding(pattern.Token, pattern.Value)
		return "Err", pattern.Value, "", errorType, true
	case *ast.MemberExpression:
		if errorType.Kind == GenericType {
			a.addNonConcreteErrorVariantDiagnostic(pattern.Property.Token, errorType, "Err(%s) requires a closed concrete error type; %s has no variants to select, so bind the payload with Err(name)", pattern.String(), typeDisplayName(errorType))
			return "", "", "", Type{}, false
		}
		patternType, ok := a.inferMemberExpression(pattern)
		if !ok || patternType.Kind == InvalidType {
			return "", "", "", Type{}, false
		}
		// rules/errors/errorhandling.md — §27.2: an open `error` channel keeps
		// concrete identity, so a concrete error variant narrows it. The key
		// is qualified because the open domain spans several error types.
		if errorType.Kind == ErrorRootType && patternType.ErrorAssignable {
			if a.tryFailureSet != nil && a.tryFailureSet.commonChannel == nil {
				if _, member := a.tryFailureSet.member(patternType); !member {
					a.addErrorAtToken(expressionToken(pattern),
						"this try cannot produce %s; its failures are %s", typeDisplayName(patternType), tryFailureSetDisplay(a.tryFailureSet.members))
					return "", "", "", Type{}, false
				}
			}
			a.reportOmittedTryHandlerPayload(pattern, patternType)
			return "Err", "", typeDisplayName(patternType) + "." + pattern.Property.Value, errorType, true
		}
		if !sameConcreteType(patternType, errorType) {
			a.addErrorAtTokenWithMetadata(expressionToken(pattern), diagnostics.InvalidTryHandlerPattern,
				fmt.Sprintf("This try can only fail with %s; name one of its variants, or use Err(_) or Err(name).", typeDisplayName(errorType)),
				"try handler pattern must match %s, got %s", typeDisplayName(errorType), typeDisplayName(patternType))
			return "", "", "", Type{}, false
		}
		a.reportOmittedTryHandlerPayload(pattern, patternType)
		return "Err", "", pattern.Property.Value, errorType, true
	default:
		a.addErrorAtTokenWithMetadata(expressionToken(errPattern.Value), diagnostics.InvalidTryHandlerPattern,
			"Inside Err(...) write _, a binding name, or a qualified error variant such as ErrorType.Variant.",
			"try handler pattern must be enum variant or identifier")
		return "", "", "", Type{}, false
	}
}
