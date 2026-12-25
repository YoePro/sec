package sema

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// returnedReferenceType is the reference type a returned expression carries,
// itself or as the success value of a Result, with its origin facts.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/arena.md — § 44.
func (a *Analyzer) returnedReferenceType(expr ast.Expression) Type {
	typ := a.expressionTypes[expr]
	if typ.Kind == ResultType && len(typ.TypeArgs) > 0 {
		return typ.TypeArgs[0]
	}
	return typ
}

// symbolizeReturnedArenas names every Arena a returned reference depends on by
// the parameter that lends it. Storage of any other Arena leaves the summary
// mixed; one the function owns was already rejected as an escaping reference.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/arena.md — §§ 4.2, 44, 68(3)–(4).
func (a *Analyzer) symbolizeReturnedArenas(origin *localReferenceOrigin) {
	var symbolic []ReferenceOriginAlternative
	for _, dependency := range origin.Arena {
		index := slices.IndexFunc(a.currentFunctionMetadata.Parameters, func(parameter FunctionParameter) bool {
			return isArenaReferenceType(parameter.Type) && dependency.Name == a.newArenaDomainID(parameter.Token, "parameter")
		})
		name := "$param:" + strconv.Itoa(index)
		if index < 0 {
			held, known := a.formalHeldArena(dependency.Name)
			if !known {
				origin.ArenaMixed = true
				continue
			}
			name = held
		}
		root := ReferenceOriginAlternative{Name: name, Storage: StorageOriginArena}
		if !slices.Contains(symbolic, root) {
			symbolic = append(symbolic, root)
		}
	}
	origin.Arena = symbolic
}

// instantiateReturnedArenas binds the Arena dependencies of a return summary
// to the Arenas this call lends, in the epoch they have when the call returns,
// and keeps the dependencies of the arguments the result refers through.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/arena.md — §§ 38, 44, 68(3)–(4).
func (a *Analyzer) instantiateReturnedArenas(result *localReferenceOrigin, summary localReferenceOrigin, actual []localReferenceOrigin, args []ast.Expression, receiver ast.Expression) {
	result.Arena, result.ArenaMixed = nil, summary.ArenaMixed
	for index, origin := range actual {
		result.ArenaMixed = result.ArenaMixed || origin.ArenaMixed || index > 0 && (len(origin.Arena) == 0) != (len(actual[0].Arena) == 0)
		for _, dependency := range origin.Arena {
			if !slices.Contains(result.Arena, dependency) {
				result.Arena = append(result.Arena, dependency)
			}
		}
	}
	result.ArenaMixed = result.ArenaMixed || len(summary.Arena) > 0 && len(actual) > len(result.Arena)
	for _, dependency := range summary.Arena {
		root, path := splitArenaRoot(dependency.Name)
		argument := receiver
		if position, isParameter := strings.CutPrefix(root, "$param:"); isParameter {
			index, err := strconv.Atoi(position)
			if err != nil || index >= len(args) {
				result.ArenaMixed = true
				continue
			}
			argument = explicitMoveSource(args[index])
		}
		domain, owner, local := a.returnedArenaDomain(argument, path)
		if domain == "" {
			result.ArenaMixed = true
			continue
		}
		result.Arena = append(result.Arena, ReferenceOriginAlternative{Name: domain, DisplayName: owner, Token: expressionToken(argument),
			Local: local, Storage: StorageOriginArena, Generation: a.arenaGenerations[domain]})
	}
}

// formalHeldArena spells the domain of an Arena inside a parameter or the
// receiver the way a caller finds it.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/arena.md — §§ 4.2, 44.
func (a *Analyzer) formalHeldArena(domain string) (string, bool) {
	for _, binding := range slices.Sorted(maps.Keys(a.heldArenas)) {
		symbol, known := a.symbols.lookup(binding)
		root, formal := a.formalRoot(binding)
		if !known || !formal || binding != "self" && symbol.Type.Kind != ReferenceType {
			continue
		}
		for _, held := range a.heldArenas[binding] {
			if held.domain == domain {
				return root + held.path, true
			}
		}
	}
	return "", false
}

// returnedArenaDomain resolves the Arena at path below an actual argument.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/arena.md — §§ 4.2, 44, 68(3)-(4).
func (a *Analyzer) returnedArenaDomain(argument ast.Expression, path string) (string, string, bool) {
	if argument == nil {
		return "", "", false
	}
	if path == "" {
		operand, _ := a.arenaOperandOf(argument)
		return operand.domain, operand.owner, operand.local
	}
	if reference, lends := argument.(*ast.RefExpression); lends {
		argument = reference.Value
	}
	place, resolved := a.resolvePlace(argument)
	if !resolved {
		return "", "", false
	}
	if place.Type.Kind == ReferenceType && place.Type.Element != nil {
		place = a.canonicalDereferencePlace(argument, place, place.Type)
	}
	arena, resolved := arenaPlaceBelow(place, path)
	if !resolved {
		return "", "", false
	}
	operand := a.arenaAtPlace(arena, arenaPlaceDisplay(arena))
	return operand.domain, operand.owner, operand.local
}

// arenaPlaceBelow extends a Place by the fields and elements of path.
// Rules: rules/memory/lifetime_analysis.md — § 28.
func arenaPlaceBelow(place Place, path string) (Place, bool) {
	for path != "" {
		step, rest := path[1:], ""
		if end := strings.IndexAny(step, ".["); end >= 0 {
			step, rest = step[:end], step[end:]
		}
		projection := PlaceProjection{Kind: PlaceField, Name: step}
		if path[0] == '[' {
			index := strings.TrimSuffix(step, "]")
			projection = PlaceProjection{Kind: PlaceIndex, DynamicIndex: index == "*"}
			if index != "*" {
				value, ok := new(big.Int).SetString(index, 10)
				if !ok {
					return Place{}, false
				}
				projection.ConstantIndex = value
			}
		}
		place, path = appendPlaceProjection(place, projection), rest
	}
	return place, true
}

// returnTypeWithArenaOrigin gives the reference a call returns, itself or as
// the success value of a Result, the Arena origins its summary names, so that
// a later use, a Reset and a further return see the same facts as for the
// allocation itself.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/arena.md — §§ 38(1–4), 44(1).
func (a *Analyzer) returnTypeWithArenaOrigin(call *ast.CallExpression, returned Type) Type {
	origin, known := a.expressionReferenceOrigins[call]
	if !known || len(origin.Arena) == 0 {
		return returned
	}
	if returned.Kind == ResultType && len(returned.TypeArgs) == 2 && typeCarriesReferenceOrigin(returned.TypeArgs[0]) {
		returned.TypeArgs = slices.Clone(returned.TypeArgs)
		returned.TypeArgs[0] = withArenaOrigins(returned.TypeArgs[0], origin)
		a.recordCallOkReference(call, returned.TypeArgs[0], origin)
	}
	return returned
}

// recordCallOkReference publishes the dynamic-epoch facts of the reference a
// call returns as the success value of a Result, when every alternative lies
// in one Arena and one epoch.
// Rules: rules/memory/reference_model.md — §§ 33, 45; rules/memory/arena.md — § 44.
func (a *Analyzer) recordCallOkReference(call *ast.CallExpression, success Type, origin localReferenceOrigin) {
	domain, generation, uniform := uniformArenaOriginJoin(origin.Arena)
	if a.summaryPass || !uniform || origin.ArenaMixed || success.Kind != ReferenceType || success.Element == nil {
		return
	}
	kind := ReferenceSharedDirect
	if success.ReferenceMutable {
		kind = ReferenceMutableDirect
	}
	site := callCalleeDefinitionToken(call)
	key := fmt.Sprintf("call-ok:%s:%d:%d", site.File, site.Line, site.Column)
	a.resolvedCallOkReferences[call] = ReferenceFacts{
		Kind: kind, Referent: semanticSnapshotType(*success.Element), MutableAuthority: success.ReferenceMutable,
		AddressSpace: AddressSpaceOrdinary, Validity: ReferenceValidityDynamicEpoch,
		InvalidationDomain: a.placeIdentities.invalidationDomain("arena:" + domain),
		EpochDependency:    a.placeIdentities.epochDependency(fmt.Sprintf("arena:%s@%d", domain, generation)),
		AddressStability:   AddressStabilityStable, Provenance: ReferenceProvenanceArena,
		Borrow: a.placeIdentities.borrow("borrow:" + key), Lifetime: a.placeIdentities.lifetime("lifetime:" + key),
	}
}

// ResolvedCallOkReferenceOf returns the caller-side facts of the reference a
// call returns as the success value of a Result; false when the call returns
// none or its Arena is not one known Arena in one epoch.
// Rules: rules/memory/reference_model.md — §§ 33, 45; rules/compiler/semantic_ir.md — § 4.
func (a *Analyzer) ResolvedCallOkReferenceOf(call *ast.CallExpression) (ReferenceFacts, bool) {
	facts, ok := a.resolvedCallOkReferences[call]
	return cloneReferenceFacts(facts), ok
}

// withArenaOrigins replaces the origin facts of a reference type.
// Rules: rules/memory/lifetime_analysis.md — Control-flow joins; rules/memory/arena.md — § 44.
func withArenaOrigins(typ Type, origin localReferenceOrigin) Type {
	first := origin.Arena[0]
	typ.ReferenceOriginName, typ.ReferenceOriginDisplayName, typ.ReferenceOriginToken = first.Name, first.DisplayName, first.Token
	typ.ReferenceOriginStorage, typ.ReferenceOriginGeneration = first.Storage, first.Generation
	typ.ReferenceOriginLocal, typ.ReferenceOriginMatchScoped = first.Local, false
	alternatives := slices.Clone(origin.Arena)
	if origin.ArenaMixed {
		alternatives = append(alternatives, ReferenceOriginAlternative{Token: lexer.Token{}, Storage: StorageOriginUnknown})
	}
	for _, alternative := range alternatives {
		typ.ReferenceOriginLocal = typ.ReferenceOriginLocal || alternative.Local
	}
	typ.ReferenceOriginAlternatives = nil
	if len(alternatives) > 1 {
		typ.ReferenceOriginAlternatives = alternatives
	}
	return typ
}
