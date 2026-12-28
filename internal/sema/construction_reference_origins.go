package sema

import (
	"strconv"
	"strings"

	"sec/internal/ast"
)

// An init stores references in the instance it builds, so a construction holds
// what its init kept of the arguments, exactly as a function that returns the
// instance does.
//
// Rules:
//   - rules/declarations/impl.md — §§ 15-16, 18
//   - rules/memory/lifetime_analysis.md — §§ 14.7, 28
//   - rules/memory/borrowing.md — §§ 12-14, 15.3

// producedType is the type of the value a call of function yields: the
// constructed type of an init, otherwise the return type.
// Rules: rules/declarations/impl.md — §§ 15-16.
func producedType(function Function) Type {
	if function.Initializer && function.ConstructionType != nil {
		return *function.ConstructionType
	}
	return function.ReturnType
}

// recordConstructedOrigin joins what the fields of the instance refer to at a
// successful end of init into the summary of the init.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/declarations/impl.md — § 15.5.
func (a *Analyzer) recordConstructedOrigin() {
	function := a.currentFunctionMetadata
	if !function.Initializer || !mayHoldBorrow(producedType(function)) {
		return
	}
	candidate := localReferenceOrigin{Contained: map[string]localReferenceOrigin{}}
	prefixContainedOrigins("", a.localRefContainers["self"].Contained, candidate.Contained)
	candidate = a.symbolizeFunctionReturnOrigin(candidate)
	for _, field := range producedType(function).Fields {
		if !mayHoldBorrow(field.Type) {
			continue
		}
		known := false
		for path := range candidate.Contained {
			known = known || strings.HasPrefix(path, "."+field.Name)
		}
		if !known {
			// What the field holds is not known: it may be any argument.
			if origin, some := argumentOrigins(function); some {
				candidate.Contained["."+field.Name] = origin
			}
		}
	}
	recomputeContainedOriginSummary(&candidate)
	if !a.hasCurrentFunctionSummary {
		a.currentFunctionSummary, a.hasCurrentFunctionSummary = candidate, true
		return
	}
	a.currentFunctionSummary = mergeLocalReferenceOrigins([]localReferenceOrigin{a.currentFunctionSummary, candidate}, false)
}

// argumentOrigins names every argument of function that carries a reference.
// Rules: rules/memory/borrowing.md — § 28(3)-(4); rules/memory/lifetime_analysis.md — § 28.1.
func argumentOrigins(function Function) (localReferenceOrigin, bool) {
	var places []Place
	for index, parameter := range function.Parameters {
		root := "$param:"
		if parameter.Variadic {
			root = typePackOriginRoot
		}
		if place, carries := parameterOriginPlace(root+strconv.Itoa(index), parameter, false); carries {
			places = append(places, place)
		}
	}
	return localOriginWithPlaces(localReferenceOrigin{}, places), len(places) != 0
}

// setConstructionReferenceOrigin gives a construction the origins of its
// resolved init call.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/borrowing.md — § 15.3.
func (a *Analyzer) setConstructionReferenceOrigin(expr *ast.NewExpression, call *ast.CallExpression) {
	delete(a.expressionReferenceOrigins, expr)
	delete(a.referenceSummaryPending, expr)
	if a.summaryPass && a.referenceSummaryPending[call] {
		a.referenceSummaryPending[expr] = true
		return
	}
	if origin, known := a.expressionReferenceOrigins[call]; known {
		a.expressionReferenceOrigins[expr] = origin
	}
}

// receiverMember spells a field of the receiver, named with or without
// `self.`, as the member of self it is.
// Rules: rules/declarations/impl.md — §§ 8, 18.
func (a *Analyzer) receiverMember(target ast.Expression) (*ast.MemberExpression, bool) {
	name, ok := target.(*ast.Identifier)
	if !ok {
		return nil, false
	}
	if symbol, known := a.symbols.lookup(name.Value); !known || !symbol.ImplicitMember {
		return nil, false
	}
	return &ast.MemberExpression{Token: name.Token, Object: &ast.Identifier{Token: name.Token, Value: "self"}, Property: name}, true
}

// carriesNoReference reports a constructed variant whose payload, if any, has
// no references although its type could carry them.
// Rules: rules/declarations/unions.md — § 5; rules/memory/lifetime_analysis.md — § 14.
func (a *Analyzer) carriesNoReference(expr ast.Expression) bool {
	plan, constructed := a.resolvedUnionConstructions[expr]
	if !constructed {
		return false
	}
	for _, operand := range plan.PayloadPreparation {
		if typeContainsReference(operand.Type, map[string]bool{}) {
			return false
		}
	}
	return true
}

// refersToNothing reports a value that certainly holds no reference although
// its type could: an empty variant, or a holder proven on every path to have
// one. A holder without a fact is not proven empty.
// Rules: rules/memory/lifetime_analysis.md — §§ 14, 28.
func (a *Analyzer) refersToNothing(expr ast.Expression) bool {
	expr = explicitMoveSource(expr)
	if a.carriesNoReference(expr) {
		return true
	}
	name, named := expr.(*ast.Identifier)
	if !named {
		return false
	}
	origin, tracked := a.localRefContainers[name.Value]
	return tracked && holdsNothing(origin)
}

// holdsNothing reports an origin known to depend on no Place at all.
// Rules: rules/memory/lifetime_analysis.md — §§ 14.7, 28.3.
func holdsNothing(origin localReferenceOrigin) bool {
	return origin.Empty && !origin.Unknown && len(origin.Contained) == 0 && len(localOriginPlaces(origin)) == 0
}

// incompleteOrigin reports an origin that leaves some dependency unnamed.
// Rules: rules/memory/lifetime_analysis.md — §§ 14.7, 28.3.
func incompleteOrigin(origin localReferenceOrigin) bool {
	if origin.Unknown {
		return true
	}
	for _, child := range origin.Contained {
		if incompleteOrigin(child) {
			return true
		}
	}
	return false
}

// bindUnknownResult makes holder borrow everything the result of a call may
// refer to when the summary of the callee does not name it: the receiver and
// every argument that carries a reference.
// Rules: rules/memory/borrowing.md — § 28(3)-(4); rules/memory/lifetime_analysis.md — §§ 14.7, 28.1.
func (a *Analyzer) bindUnknownResult(call *ast.CallExpression, holder string) {
	if callee, known := a.expressionTypes[call.Callee]; known && callee.Kind == FunctionType {
		// A closure may return what it captured.
		a.bindBorrowHoldersFromExpression(call.Callee, holder)
	}
	resolved, known := a.resolvedCalls[call]
	if !known {
		for _, argument := range call.Arguments {
			a.bindBorrowHoldersFromExpression(argument, holder)
		}
		return
	}
	function := resolved.Function
	arguments := call.Arguments
	bind := func(root string, receiver ast.Expression) {
		origin, known := a.actualOriginForSummaryRoot(root, arguments, receiver)
		if known {
			origin.Mutable = function.ReturnType.ReferenceMutable
			a.registerBorrowFromReturnedOrigin(holder, origin, call.Token)
		}
	}
	if member, method := call.Callee.(*ast.MemberExpression); method && !function.Static && function.ImplTarget != "" {
		bind("$receiver", member.Object)
	}
	for index, parameter := range function.Parameters {
		if !parameter.Ref && !mayHoldBorrow(parameter.Type) {
			continue
		}
		last := index
		if parameter.Variadic {
			last = len(arguments) - 1
		}
		for position := index; position <= last; position++ {
			bind("$param:"+strconv.Itoa(position), nil)
		}
	}
}

// emptyAbove reports that origin holds a value at path, or around it, that
// refers to nothing.
// Rules: rules/memory/lifetime_analysis.md — §§ 11, 14.
func emptyAbove(origin localReferenceOrigin, path string) bool {
	if holdsNothing(origin) {
		return true
	}
	for key, child := range origin.Contained {
		if rest, inside := strings.CutPrefix(path, key); child.Empty && inside && (rest == "" || rest[0] == '.' || rest[0] == '[') {
			return true
		}
	}
	return false
}
