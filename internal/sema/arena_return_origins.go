package sema

import (
	"fmt"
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
		if index < 0 {
			origin.ArenaMixed = true
			continue
		}
		root := ReferenceOriginAlternative{Name: "$param:" + strconv.Itoa(index), Storage: StorageOriginArena}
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
func (a *Analyzer) instantiateReturnedArenas(result *localReferenceOrigin, summary localReferenceOrigin, actual []localReferenceOrigin, args []ast.Expression) {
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
		index, err := strconv.Atoi(strings.TrimPrefix(dependency.Name, "$param:"))
		if err != nil || index >= len(args) {
			result.ArenaMixed = true
			continue
		}
		argument := explicitMoveSource(args[index])
		if reference, borrowed := argument.(*ast.RefExpression); borrowed {
			argument = reference.Value
		}
		domain, owner, local := "", "", false
		if arena, named := argument.(*ast.Identifier); named {
			domain, owner, local = a.argumentArenaDomain(arena)
		}
		if domain == "" {
			result.ArenaMixed = true
			continue
		}
		result.Arena = append(result.Arena, ReferenceOriginAlternative{Name: domain, DisplayName: owner, Token: expressionToken(args[index]),
			Local: local, Storage: StorageOriginArena, Generation: a.arenaGenerations[domain]})
	}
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
