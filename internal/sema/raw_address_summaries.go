package sema

import (
	"reflect"
	"strconv"

	"sec/internal/ast"
)

// What is known about a raw address also follows it out of a function and
// through the aggregates that store it.
//
// Rules:
//   - rules/memory/raw_pointers.md — §§ 18(5), 24(3)-(7)
//   - rules/memory/unsafe.md — §§ 21(3)-(5), 22(4)
//   - rules/memory/lifetime_analysis.md — § 28

// rawAddressSummary is the address a function returns, in terms of its
// parameters. Conflicting returns leave an unknown summary.
// Rules: rules/memory/lifetime_analysis.md — § 28.2; rules/memory/raw_pointers.md — § 24(3)-(4).
type rawAddressSummary struct {
	Unknown bool
	Known   rawPointerKnowledge
	// Origin names caller storage by the reference parameter that lends it.
	Origin *localReferenceOrigin
}

// equal compares summaries between two inference rounds.
// Rules: rules/compiler/compiler_analysis.md — § 14(2).
func (summary *rawAddressSummary) equal(other *rawAddressSummary) bool {
	return reflect.DeepEqual(summary, other)
}

// recordReturnedRawAddress joins one returned address into the summary of the
// current function.
// Rules: rules/memory/lifetime_analysis.md — § 28.2; rules/memory/raw_pointers.md — § 24(3)-(7).
func (a *Analyzer) recordReturnedRawAddress(returnType Type, expr ast.Expression) {
	if returnType.Kind != RawPtrType || a.inLambda {
		return
	}
	summary := &rawAddressSummary{Unknown: true}
	if known, found := a.rawPointerKnowledgeOf(expr); found {
		summary = a.symbolicRawAddress(known, expr)
	}
	if a.currentRawAddress != nil && !a.currentRawAddress.equal(summary) {
		summary = &rawAddressSummary{Unknown: true}
	}
	a.currentRawAddress = summary
}

// symbolicRawAddress rewrites a returned address in terms of the parameters.
// Storage of the function itself ends at the return.
// Rules: rules/memory/raw_pointers.md — §§ 22(6), 24(1)-(7).
func (a *Analyzer) symbolicRawAddress(known rawPointerKnowledge, expr ast.Expression) *rawAddressSummary {
	unknown := &rawAddressSummary{Unknown: true}
	if known.Arena != nil {
		return unknown
	}
	place := known.Origin
	known.Origin = nil
	if place == nil {
		return &rawAddressSummary{Known: known}
	}
	if len(place.AlternativeOrigins) != 0 || place.AmbiguousProvenance {
		return unknown
	}
	root, found := a.symbols.lookup(place.Root)
	if !found {
		return unknown
	}
	if root.Local && root.Type.Kind != ReferenceType && !typeContainsReference(root.Type, map[string]bool{}) {
		return &rawAddressSummary{Known: rawPointerKnowledge{Ended: place.String(), EndedFrom: expressionToken(expr)}}
	}
	if !root.Parameter && root.Local {
		return unknown
	}
	symbolic := clonePlace(*place)
	symbolic.ReferenceHolder = ""
	origin := a.symbolizeFunctionReturnOrigin(localOriginWithPlaces(localReferenceOrigin{Name: symbolic.Root, Token: symbolic.RootToken}, []Place{symbolic}))
	if origin.Unknown {
		return unknown
	}
	return &rawAddressSummary{Known: known, Origin: &origin}
}

// recordRawAddressCall applies the summary of a function returning a raw
// address to the arguments of one call.
// Rules: rules/memory/lifetime_analysis.md — § 28.2; rules/memory/raw_pointers.md — § 24(3).
func (a *Analyzer) recordRawAddressCall(call *ast.CallExpression, function Function, args []ast.Expression, isMethodCall bool) {
	delete(a.rawAddressCalls, call)
	summary := function.rawAddress
	if function.ReturnType.Kind != RawPtrType || summary == nil || summary.Unknown {
		return
	}
	var receiver ast.Expression
	if member, ok := call.Callee.(*ast.MemberExpression); ok && isMethodCall {
		receiver = member.Object
	}
	known := summary.Known
	if known.Parameter != "" {
		passed, found := rawPointerKnowledge{}, false
		for index, argument := range args {
			if known.Parameter == "$param:"+strconv.Itoa(index) {
				passed, found = a.rawPointerKnowledgeOf(argument)
			}
		}
		if !found {
			return
		}
		known = passed
	}
	if summary.Origin != nil {
		origin := a.instantiateFunctionReturnOrigin(*summary.Origin, args, receiver, call)
		places := localOriginPlaces(origin)
		if origin.Unknown || len(places) != 1 {
			return
		}
		place := clonePlace(places[0])
		known.Origin = &place
	}
	if a.rawAddressCalls == nil {
		a.rawAddressCalls = map[*ast.CallExpression]rawPointerKnowledge{}
	}
	a.rawAddressCalls[call] = known
}

// recordStoredRawPointers keeps the facts of the pointers an aggregate literal
// or a copied aggregate stores in a binding that never changes.
// Rules: rules/memory/raw_pointers.md — §§ 5.1, 24(3).
func (a *Analyzer) recordStoredRawPointers(name string, symbol Symbol, value ast.Expression) {
	if symbol.Type.Kind != StructType && symbol.Type.Kind != ArrayType {
		return
	}
	parts := map[string]rawPointerKnowledge{}
	a.collectStoredRawPointers("", value, parts)
	if len(parts) != 0 {
		symbol.RawPointerParts = parts
		a.symbols.set(name, symbol)
	}
}

// collectStoredRawPointers lists the known pointers inside one stored value.
// Rules: rules/memory/raw_pointers.md — §§ 5.1, 24(3).
func (a *Analyzer) collectStoredRawPointers(path string, value ast.Expression, parts map[string]rawPointerKnowledge) {
	if a.expressionTypes[value].Kind == RawPtrType {
		if known, found := a.rawPointerKnowledgeOf(value); found {
			parts[path] = known
		}
		return
	}
	switch value := value.(type) {
	case *ast.Identifier:
		if source, ok := a.symbols.lookup(value.Value); ok && a.rawPointerBindingKeepsFacts(source) {
			for below, known := range source.RawPointerParts {
				parts[path+below] = known
			}
		}
	case *ast.PrefixExpression:
		if value.Operator == "<-" {
			a.collectStoredRawPointers(path, value.Right, parts)
		}
	case *ast.StructLiteral:
		for _, field := range value.Fields {
			if field != nil && !field.Spread && field.Name != nil && field.Value != nil {
				a.collectStoredRawPointers(path+"."+field.Name.Value, field.Value, parts)
			}
		}
	case *ast.ArrayLiteral:
		for index, element := range value.Elements {
			if _, spread := element.(*ast.SpreadExpression); spread {
				return
			}
			a.collectStoredRawPointers(path+"["+strconv.Itoa(index)+"]", element, parts)
		}
	}
}

// storedRawPointerKnowledge reads the facts of a pointer stored at a constant
// path of an aggregate binding.
// Rules: rules/memory/raw_pointers.md — § 24(3)-(4).
func (a *Analyzer) storedRawPointerKnowledge(value ast.Expression) (rawPointerKnowledge, bool) {
	root, path, ok := a.aggregateAccessPath(value)
	if !ok || path == "" {
		return rawPointerKnowledge{}, false
	}
	symbol, found := a.symbols.lookup(root)
	if !found || !a.rawPointerBindingKeepsFacts(symbol) {
		return rawPointerKnowledge{}, false
	}
	known, stored := symbol.RawPointerParts[path]
	return known, stored
}
