// Escape diagnostics preserve the existing lifetime decisions while assigning
// stable identities, origin locations and remedies at their actual escape sinks.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic architecture",
// "Diagnostic categories", "Diagnostic quality"; rules/tooling/diagnostics.md.
package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sort"
	"strings"
)

// reportEscapeDiagnostic publishes a registered lifetime escape failure with
// category-specific help; unknown provenance explains a missing proof rather
// than asserting a concrete dangling reference.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic quality",
// "Precision exhaustion"; rules/declarations/functions.md — §32.
func (a *Analyzer) reportEscapeDiagnostic(token, origin lexer.Token, id, format string, args ...any) {
	help := ""
	switch id {
	case diagnostics.EscapeLocalStorage:
		help = "The returned reference or carrier outlives this invocation's local storage. Return an owned value or a reference into storage owned by the caller."
	case diagnostics.EscapeOuterPlace:
		help = "The destination can outlive the local referent. Store an owned value or a reference whose storage remains valid for the destination's complete use."
	case diagnostics.StaticStoreOfShortLivedReference, diagnostics.ThreadLocalStoreOfShortLivedReference:
		help = "Static and thread-local storage outlives every invocation. Store an owned value, or a reference whose referent is itself static storage."
	case diagnostics.EscapeMatchPayload:
		help = "This payload reference is valid only in the active match arm. Use it within that arm or transfer an owned payload instead."
	case diagnostics.EscapeClosureCapture:
		help = "The returned closure can outlive the captured local referent. Capture an owned value or a reference into caller-owned storage with a sufficient lifetime."
	case diagnostics.EscapeProvenanceUnknown:
		help = "Control-flow provenance is unknown, so the compiler cannot prove that the returned reference remains valid. Return a reference with a known caller-owned origin or return an owned value."
	case diagnostics.EscapeVariadicPack:
		help = "The variadic pack is valid only during this invocation. Construct and return an independently owned result instead of returning the pack."
	}
	before := len(a.errors)
	a.addErrorAtTokenWithPreviousMetadata(token, origin, id, help, format, args...)
	if len(a.errors) > before {
		a.errors[len(a.errors)-1].EscapeCauses = a.escapeDiagnosticCause(token, origin, id, nil)
	}
}

// checkReturningReferenceToLocal rejects returned direct and projected references into local or match-arm storage.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic categories", "Diagnostic quality";
// rules/memory/lifetime_analysis.md — §§1–4; rules/declarations/lambda-functions.md — §24.
func (a *Analyzer) checkReturningReferenceToLocal(functionName string, returnType Type, valueType Type, expr ast.Expression) bool {
	if !typeCarriesReferenceOrigin(returnType) || !typeCarriesReferenceOrigin(valueType) {
		return false
	}
	if call, ok := expr.(*ast.CallExpression); ok {
		if origin, tracked := a.expressionReferenceOrigins[call]; tracked {
			return a.checkTrackedReturnedReferenceOrigin(functionName, expr, origin)
		}
	}
	if origin, ok := a.containedOriginForAccess(expr); ok {
		return a.checkTrackedReturnedReferenceOrigin(functionName, expr, origin)
	}
	if valueType.ReferenceOriginMatchScoped {
		a.reportEscapeExpressionDiagnostic(expr, valueType.ReferenceOriginToken, diagnostics.EscapeMatchPayload, "function %s cannot return a branch-scoped union payload reference", functionName)
		return true
	}
	if !valueType.ReferenceOriginLocal {
		return false
	}
	originName := a.referenceOriginDisplayName(valueType.ReferenceOriginName)
	if valueType.ReferenceOriginStorage == StorageOriginArena && valueType.ReferenceOriginDisplayName != "" {
		originName = "storage of arena " + valueType.ReferenceOriginDisplayName
	}
	if originName == "" {
		originName = "local value"
	}
	if functionName == "lambda" {
		a.reportEscapeExpressionDiagnostic(expr, valueType.ReferenceOriginToken, diagnostics.EscapeLocalStorage, "lambda cannot return reference to local variable %s", originName)
		return true
	}
	a.reportEscapeExpressionDiagnostic(expr, valueType.ReferenceOriginToken, diagnostics.EscapeLocalStorage, "function %s cannot return reference to local variable %s", functionName, originName)
	return true
}

// checkReturningLocalArenaStorage rejects returning a whole Result whose
// success value refers to storage of an Arena this function owns.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic categories"; rules/memory/arena.md — § 44(1);
// rules/errors/errorhandling.md — § 7.
func (a *Analyzer) checkReturningLocalArenaStorage(functionName string, valueType Type, expr ast.Expression) bool {
	if valueType.Kind != ResultType || len(valueType.TypeArgs) == 0 {
		return false
	}
	for _, origin := range arenaOriginAlternatives(valueType.TypeArgs[0]) {
		if !origin.Local {
			continue
		}
		subject := "function " + functionName
		if functionName == "lambda" {
			subject = "lambda"
		}
		a.reportEscapeExpressionDiagnostic(expr, origin.Token, diagnostics.EscapeLocalStorage, "%s cannot return a reference to storage of local arena %s", subject, origin.DisplayName)
		return true
	}
	return false
}

// checkTrackedReturnedReferenceOrigin checks tracked return provenance without treating unknown origins as a proven dangling reference.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic categories", "Diagnostic quality";
// rules/memory/lifetime_analysis.md — §§1–4; rules/declarations/lambda-functions.md — §24.
func (a *Analyzer) checkTrackedReturnedReferenceOrigin(functionName string, expr ast.Expression, origin localReferenceOrigin) bool {
	if origin.Unknown {
		a.reportEscapeExpressionDiagnostic(expr, lexer.Token{}, diagnostics.EscapeProvenanceUnknown, "function %s cannot return reference with unknown control-flow provenance", functionName)
		return true
	}
	if origin.MatchScoped {
		a.reportEscapeExpressionDiagnostic(expr, origin.Token, diagnostics.EscapeMatchPayload, "function %s cannot return a branch-scoped union payload reference", functionName)
		return true
	}
	if !origin.Local {
		// The aggregate/call result can be local while the referenced storage
		// is exclusively caller-owned.
		return false
	}
	originName := a.referenceOriginDisplayName(origin.Name)
	if originName == "" {
		originName = "local value"
	}
	if functionName == "lambda" {
		a.reportEscapeExpressionDiagnostic(expr, origin.Token, diagnostics.EscapeLocalStorage, "lambda cannot return reference to %s", localOriginNoun(originName))
		return true
	}
	a.reportEscapeExpressionDiagnostic(expr, origin.Token, diagnostics.EscapeLocalStorage, "function %s cannot return reference to %s", functionName, localOriginNoun(originName))
	return true
}

// checkExpressionEscapesLocalReference rejects returned carriers that retain a reference into local storage.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic categories", "Diagnostic quality";
// rules/memory/lifetime_analysis.md — §§1–4; rules/declarations/lambda-functions.md — §24.
func (a *Analyzer) checkExpressionEscapesLocalReference(functionName string, expr ast.Expression) bool {
	originName, originToken, ok := a.localReferenceOriginInExpression(expr)
	if !ok {
		originName, originToken, ok = a.localEnvironmentOrigin(expr)
	}
	if !ok {
		return false
	}
	if originName == "" {
		originName = "local value"
	}
	if functionName == "lambda" {
		a.reportEscapeExpressionDiagnostic(expr, originToken, diagnostics.EscapeLocalStorage, "lambda cannot return value containing reference to %s", localOriginNoun(originName))
		return true
	}
	a.reportEscapeExpressionDiagnostic(expr, originToken, diagnostics.EscapeLocalStorage, "function %s cannot return value containing reference to %s", functionName, localOriginNoun(originName))
	return true
}

// checkExpressionEscapesMatchPayload rejects returned carriers that retain a match-arm payload reference.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic categories", "Diagnostic quality";
// rules/memory/lifetime_analysis.md — §§1–4; rules/declarations/lambda-functions.md — §24.
func (a *Analyzer) checkExpressionEscapesMatchPayload(functionName string, expr ast.Expression) bool {
	_, originToken, ok := a.matchScopedReferenceOriginInExpression(expr)
	if !ok {
		return false
	}
	a.reportEscapeExpressionDiagnostic(expr, originToken, diagnostics.EscapeMatchPayload, "function %s cannot return a value containing a branch-scoped union payload reference", functionName)
	return true
}

// checkAssignmentEscapesLocalReference rejects local reference writes into storage beyond the current invocation.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic categories", "Diagnostic quality";
// rules/memory/lifetime_analysis.md — §§1–4; rules/declarations/lambda-functions.md — §24.
func (a *Analyzer) checkAssignmentEscapesLocalReference(target ast.Expression, value ast.Expression) bool {
	if a.checkAssignmentEscapesMatchPayload(target, value) {
		return true
	}
	if a.rejectFreeSelfReferenceEscape(target, value) {
		return true
	}
	originName, originToken, ok := a.localReferenceOriginInExpression(value)
	if !ok {
		return a.checkReferenceStoreLifetime(target, value)
	}
	targetRoot, ok := storeRootName(target)
	if !ok {
		return a.checkReferenceStoreLifetime(target, value)
	}
	targetSymbol, ok := a.symbols.lookup(targetRoot)
	if !ok {
		return false
	}
	// A reference parameter is a local binding over caller-owned storage. Writes
	// through its projected Place therefore cross the function boundary even
	// though the parameter symbol itself is local.
	if targetSymbol.Local && targetSymbol.Type.Kind != ReferenceType {
		return a.checkReferenceStoreLifetime(target, value)
	}
	if originName == "" {
		originName = "local value"
	}
	a.recordOuterPlaceEscapeFact(value, originName, originToken)
	a.reportEscapeAssignmentDiagnostic(target, value, originToken, diagnostics.EscapeOuterPlace, "cannot store reference to local variable %s into %s", originName, targetRoot)
	return true
}

// storeRootName is the binding a store goes through. `*r = value` writes the
// storage behind r, as a write to one of its fields does.
// Rules: rules/memory/references.md — §§ 7(1)-(8), 10(1)-(6); rules/memory/lifetime_analysis.md — §§ 12.1, 15.1.
func storeRootName(target ast.Expression) (string, bool) {
	switch target := target.(type) {
	case *ast.PrefixExpression:
		if dereference, ok := dereferenceExpression(target); ok {
			return storeRootName(dereference.Right)
		}
		return "", false
	case *ast.MemberExpression:
		return storeRootName(target.Object)
	case *ast.IndexExpression:
		return storeRootName(target.Left)
	case *ast.SliceExpression:
		return storeRootName(target.Left)
	}
	return borrowRootName(target)
}

// checkAssignmentEscapesMatchPayload rejects payload reference writes beyond the active match arm.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic categories", "Diagnostic quality";
// rules/memory/lifetime_analysis.md — §§1–4; rules/declarations/lambda-functions.md — §24.
func (a *Analyzer) checkAssignmentEscapesMatchPayload(target ast.Expression, value ast.Expression) bool {
	_, originToken, ok := a.matchScopedReferenceOriginInExpression(value)
	if !ok {
		return false
	}
	targetRoot, rootOK := borrowRootName(target)
	if rootOK {
		if symbol, symbolOK := a.symbols.lookup(targetRoot); symbolOK && symbol.Local && symbol.ScopeDepth >= a.scopeDepth {
			return false
		}
	}
	a.reportEscapeAssignmentDiagnostic(target, value, originToken, diagnostics.EscapeMatchPayload, "cannot store branch-scoped union payload reference outside its match arm")
	return true
}

// checkReturningLambdaCapturingLocalReference rejects returned closures capturing references into local storage.
// Rules: rules/analysis/escape_analysis.md — "Diagnostic categories", "Diagnostic quality";
// rules/memory/lifetime_analysis.md — §§1–4; rules/declarations/lambda-functions.md — §24.
func (a *Analyzer) checkReturningLambdaCapturingLocalReference(functionName string, expr ast.Expression) bool {
	if operand, converted := a.borrowKeepingConversion(expr); converted {
		return a.checkReturningLambdaCapturingLocalReference(functionName, operand)
	}
	lambda, ok := expr.(*ast.LambdaExpression)
	if !ok {
		return false
	}
	for _, capture := range lambda.Captures {
		if capture.Name == nil {
			continue
		}
		symbol, ok := a.symbols.lookup(capture.Name.Value)
		if ok && capture.IsBorrow() && symbol.Local {
			// §24: the returned closure would outlive the borrowed local.
			if functionName == "lambda" {
				a.reportEscapeExpressionDiagnostic(capture.Name, symbol.Token, diagnostics.EscapeClosureCapture, "lambda cannot return lambda borrowing local variable %s", capture.Name.Value)
				return true
			}
			a.reportEscapeExpressionDiagnostic(capture.Name, symbol.Token, diagnostics.EscapeClosureCapture, "function %s cannot return lambda borrowing local variable %s", functionName, capture.Name.Value)
			return true
		}
		if !ok || symbol.Type.Kind != ReferenceType || !symbol.Type.ReferenceOriginLocal {
			continue
		}
		originName := symbol.Type.ReferenceOriginName
		if originName == "" {
			originName = "local value"
		}
		if functionName == "lambda" {
			a.reportEscapeExpressionDiagnostic(capture.Name, symbol.Type.ReferenceOriginToken, diagnostics.EscapeClosureCapture, "lambda cannot return lambda capturing reference to local variable %s", originName)
			return true
		}
		a.reportEscapeExpressionDiagnostic(capture.Name, symbol.Type.ReferenceOriginToken, diagnostics.EscapeClosureCapture, "function %s cannot return lambda capturing reference to local variable %s", functionName, originName)
		return true
	}
	return false
}

// referenceOriginDisplayName presents a compiler-owned ArenaDomain identity as
// the storage of the visible Arena binding that owns it, so diagnostics name
// source bindings rather than internal domain identities.
// Rules: rules/tooling/diagnostics.md — mentor-quality source names; rules/memory/arena.md — §4.2.
func (a *Analyzer) referenceOriginDisplayName(name string) string {
	if !strings.HasPrefix(name, "$arena-domain") {
		return name
	}
	owners, references := []string{}, []string{}
	for binding, symbol := range a.symbols.all() {
		if symbol.Type.ArenaDomainID != name {
			continue
		}
		if symbol.Type.Kind == ReferenceType {
			references = append(references, binding)
		} else if symbol.Type.Name == "Arena" {
			owners = append(owners, binding)
		}
	}
	if len(owners) == 0 {
		owners = references
	}
	if len(owners) == 0 {
		return "Arena storage"
	}
	sort.Strings(owners)
	return "storage of arena " + owners[0]
}

// localOriginNoun names a local escape origin: a local variable, or a
// call-lifetime temporary (MD-076) that is already named as such.
func localOriginNoun(originName string) string {
	if strings.HasPrefix(originName, "temporary ") {
		return originName
	}
	return "local variable " + originName
}

// rejectFreeSelfReferenceEscape keeps every reference to self or its storage
// inside the free body: it may be stored in self's own storage or in a local
// of free, never through a reference (a field that borrows other storage) or
// into storage outside free, which outlives self's destruction.
// Rules: rules/memory/destruction.md — § 15.3(2), § 35.8(3); rules/analysis/escape_analysis.md — "Diagnostic categories".
func (a *Analyzer) rejectFreeSelfReferenceEscape(target ast.Expression, value ast.Expression) bool {
	if !a.currentFunctionMetadata.CustomFree {
		return false
	}
	token, references := a.selfReferenceIn(value)
	if !references {
		return false
	}
	place, resolved := a.resolvePlace(target)
	if !resolved {
		return false
	}
	if (place.Root == "self" || place.RootKind == PlaceRootLocal) && !placeHasDereference(place) {
		return false
	}
	a.reportEscapeAssignmentDiagnostic(target, value, token, diagnostics.EscapeOuterPlace,
		"free cannot store a reference to self into %s, which outlives the destruction of self", place.String())
	return true
}

// selfReferenceIn reports a value that refers to self's own storage: a
// borrow of a self Place (not through a reference field), a holder whose
// origin is self, or a closure capturing either.
// Rules: rules/memory/destruction.md — § 15.3(2).
func (a *Analyzer) selfReferenceIn(value ast.Expression) (lexer.Token, bool) {
	switch value := a.convertedOperand(value).(type) {
	case *ast.RefExpression:
		if place, ok := a.resolvePlace(value.Value); ok && place.Root == "self" && !placeHasDereference(place) {
			return value.Token, true
		}
	case *ast.SliceExpression:
		if place, ok := a.resolvePlace(value.Left); ok && place.Root == "self" && !placeHasDereference(place) && place.Type.Kind != ReferenceType && place.Type.Kind != SliceType {
			return expressionToken(value), true
		}
	case *ast.Identifier:
		if symbol, ok := a.symbols.lookup(value.Value); ok && typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.ReferenceOriginName == "self" {
			return value.Token, true
		}
	case *ast.LambdaExpression:
		for _, capture := range a.lambdaBorrowCaptures[value] {
			if capture.Place.Root == "self" && !placeHasDereference(capture.Place) {
				return capture.Token, true
			}
		}
		for _, capture := range value.Captures {
			if capture.Name == nil {
				continue
			}
			if symbol, ok := a.symbols.lookup(capture.Name.Value); ok && typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.ReferenceOriginName == "self" {
				return capture.Name.Token, true
			}
		}
	}
	return lexer.Token{}, false
}
