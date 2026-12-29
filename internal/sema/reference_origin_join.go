package sema

import (
	"fmt"
	"sort"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// ReferenceOriginAlternative is one possible referent's validity dependency.
// Origin identity and epoch remain distinct; alternatives are not concurrent
// references and never assert that all paths select the same storage.
// Rules: rules/memory/arena.md — §§4.2,4.5,36,44;
// rules/memory/lifetime_analysis.md — §11.1–11.3.
type ReferenceOriginAlternative struct {
	Name               string
	Token              lexer.Token
	Local, MatchScoped bool
	Storage            StorageOrigin
	Generation         int
	DisplayName        string
}

// referenceOriginAlternativesForExpression propagates a holder's joined
// dependencies through derived references, slices and field projections.
// Rules: rules/memory/arena.md — §§38,44;
// rules/memory/lifetime_analysis.md — §8.1, §11.2.
func (a *Analyzer) referenceOriginAlternativesForExpression(expr ast.Expression) []ReferenceOriginAlternative {
	if tried, ok := expr.(*ast.TryExpression); ok {
		if plan, known := a.resolvedTries[tried]; known && plan.Kind == ResolvedTryHandledResult && len(plan.SuccessType.ReferenceOriginAlternatives) > 0 {
			return referenceOriginAlternatives(plan.SuccessType)
		}
	}

	switch value := expr.(type) {
	case *ast.SliceExpression:
		return a.referenceOriginAlternativesForExpression(value.Left)
	case *ast.RefExpression:
		return a.referenceOriginAlternativesForExpression(value.Value)
	}
	if origin, ok := a.knownReturnedReferenceOrigin(expr); ok {
		return a.returnedReferenceDependencies(origin)
	}
	root, ok := borrowRootName(expr)
	if !ok {
		return nil
	}
	symbol, ok := a.symbols.lookup(root)
	if !ok || !typeCarriesReferenceOrigin(symbol.Type) {
		return nil
	}
	return append([]ReferenceOriginAlternative(nil), symbol.Type.ReferenceOriginAlternatives...)
}

// referenceOriginAlternatives reads the complete origin set, including the
// legacy single-origin representation, without exposing its mutable slice.
// Rules: rules/memory/lifetime_analysis.md — §11.1–11.3.
func referenceOriginAlternatives(typ Type) []ReferenceOriginAlternative {
	if len(typ.ReferenceOriginAlternatives) != 0 {
		return append([]ReferenceOriginAlternative(nil), typ.ReferenceOriginAlternatives...)
	}
	return []ReferenceOriginAlternative{{Name: typ.ReferenceOriginName, Token: typ.ReferenceOriginToken,
		Local: typ.ReferenceOriginLocal, MatchScoped: typ.ReferenceOriginMatchScoped,
		Storage: typ.ReferenceOriginStorage, Generation: typ.ReferenceOriginGeneration,
		DisplayName: typ.ReferenceOriginDisplayName}}
}

// joinedReferenceOrigin preserves all continuing origins in deterministic
// order. The strongest scalar representative remains for legacy consumers;
// validity consumers must inspect the complete set, not this representative.
// Rules: rules/memory/lifetime_analysis.md — Control-flow joins;
// rules/memory/arena.md — §§36,38,44.
func joinedReferenceOrigin(types ...Type) Type {
	result := types[0]
	seen := map[ReferenceOriginAlternative]bool{}
	var origins []ReferenceOriginAlternative
	for _, typ := range types {
		if strongerReferenceOrigin(typ, result) {
			result = typ
		}
		for _, origin := range referenceOriginAlternatives(typ) {
			if !seen[origin] {
				seen[origin] = true
				origins = append(origins, origin)
			}
		}
	}
	sort.Slice(origins, func(i, j int) bool {
		left, right := origins[i], origins[j]
		if left.Name != right.Name {
			return left.Name < right.Name
		}
		if left.Generation != right.Generation {
			return left.Generation < right.Generation
		}
		if left.Storage != right.Storage {
			return left.Storage < right.Storage
		}
		if left.Token.File != right.Token.File {
			return left.Token.File < right.Token.File
		}
		if left.Token.Line != right.Token.Line {
			return left.Token.Line < right.Token.Line
		}
		if left.Token.Column != right.Token.Column {
			return left.Token.Column < right.Token.Column
		}
		if left.Local != right.Local {
			return !left.Local
		}
		if left.MatchScoped != right.MatchScoped {
			return !left.MatchScoped
		}
		if left.Token != right.Token {
			return fmt.Sprintf("%#v", left.Token) < fmt.Sprintf("%#v", right.Token)
		}
		return left.DisplayName < right.DisplayName
	})
	result.ReferenceOriginAlternatives = nil
	if len(origins) > 1 {
		result.ReferenceOriginAlternatives = origins
	}
	return result
}

// captureReferenceOrigins snapshots the reference-origin type of every
// reference-carrying binding at the end of a branch. Branch analysis restores
// the outer symbol table, so without this snapshot an origin a branch gives
// an outer reference holder (for example a holder rebound to Arena storage)
// would be lost at the join.
// Rules: rules/memory/lifetime_analysis.md — §11.1–11.2.
func captureReferenceOrigins(symbols *symbolTable) map[string]Type {
	origins := map[string]Type{}
	for name, symbol := range symbols.all() {
		if typeCarriesReferenceOrigin(symbol.Type) {
			origins[name] = symbol.Type
		}
	}
	return origins
}

// mergeContinuingReferenceOrigins joins the reference origins of the outer
// bindings over every branch that reaches the join. A branch without a
// snapshot (a fallthrough or omitted branch) keeps the pre-branch origin.
// When branches disagree every possible origin and expected generation is
// retained, so no Arena domain disappears from later validity checks.
//
// Rules:
//   - rules/memory/arena.md — §§36(1–4), 44(1–2) (dependencies across Reset/Release)
//   - rules/corrections/applied/correction25-20260823.md, correction28-20260823.md — corrected branch/switch/loop generation-state propagation
//   - rules/control-flow/flowcontrol_if.md — § 27 "Sema and flow-analysis requirements"
//   - rules/memory/lifetime_analysis.md — control-flow joins
func (a *Analyzer) mergeContinuingReferenceOrigins(branches ...branchAnalysis) {
	for name, symbol := range a.symbols.all() {
		if !typeCarriesReferenceOrigin(symbol.Type) {
			continue
		}
		var candidates []Type
		for _, branch := range branches {
			if !branch.continues {
				continue
			}
			candidate := symbol.Type
			if branch.referenceOrigins != nil {
				if origin, ok := branch.referenceOrigins[name]; ok {
					candidate = origin
				}
			}
			candidates = append(candidates, candidate)
		}
		if len(candidates) == 0 {
			continue
		}
		chosen := joinedReferenceOrigin(candidates...)
		if sameReferenceOriginType(chosen, symbol.Type) {
			continue
		}
		symbol.Type = referenceTypeWithOrigin(symbol.Type, chosen)
		a.symbols.set(name, symbol)
	}
}

// referenceOriginRank selects the conservative legacy representative; the
// full set separately owns Arena validity.
// Rules: rules/memory/lifetime_analysis.md — §11.2.
func referenceOriginRank(typ Type) int {
	switch {
	case typ.ReferenceOriginStorage == StorageOriginArena && typ.ReferenceOriginName != "":
		return 3
	case typ.ReferenceOriginLocal || typ.ReferenceOriginMatchScoped:
		return 2
	default:
		return 1
	}
}

// strongerReferenceOrigin retains legacy representative ordering and oldest epochs.
// Rules: rules/memory/lifetime_analysis.md — §11.2; rules/memory/arena.md — §38.
func strongerReferenceOrigin(candidate, current Type) bool {
	candidateRank, currentRank := referenceOriginRank(candidate), referenceOriginRank(current)
	if candidateRank != currentRank {
		return candidateRank > currentRank
	}
	return candidateRank == 3 && candidate.ReferenceOriginName == current.ReferenceOriginName &&
		candidate.ReferenceOriginGeneration < current.ReferenceOriginGeneration
}

// sameReferenceOriginType detects convergence of both representative and alternatives.
// Rules: rules/memory/lifetime_analysis.md — §11.2–11.3.
func sameReferenceOriginType(left, right Type) bool {
	leftOrigins, rightOrigins := referenceOriginAlternatives(left), referenceOriginAlternatives(right)
	if len(leftOrigins) != len(rightOrigins) {
		return false
	}
	for i := range leftOrigins {
		if leftOrigins[i] != rightOrigins[i] {
			return false
		}
	}
	return left.ReferenceOriginName == right.ReferenceOriginName && left.ReferenceOriginLocal == right.ReferenceOriginLocal &&
		left.ReferenceOriginMatchScoped == right.ReferenceOriginMatchScoped && left.ReferenceOriginStorage == right.ReferenceOriginStorage &&
		left.ReferenceOriginGeneration == right.ReferenceOriginGeneration && left.ReferenceOriginToken == right.ReferenceOriginToken
}

// loopHeaderReferenceOrigins joins outer reference-holder origins at a loop
// header over the entry and every edge that reaches the next test. Only
// bindings whose joined origin differs from the entry are returned; an empty
// result means the header origins are already a fixed point.
// Rules: rules/memory/lifetime_analysis.md — §11.3(1–4).
func loopHeaderReferenceOrigins(symbols *symbolTable, entry map[string]Type, frame loopBreakFrame) map[string]Type {
	changed := map[string]Type{}
	for name, symbol := range symbols.all() {
		if !typeCarriesReferenceOrigin(symbol.Type) {
			continue
		}
		chosen := symbol.Type
		if origin, ok := entry[name]; ok {
			chosen = origin
		}
		for _, edge := range frame.continues {
			if origin, ok := edge.referenceOrigins[name]; ok {
				chosen = joinedReferenceOrigin(chosen, origin)
			}
		}
		if !sameReferenceOriginType(chosen, symbol.Type) {
			changed[name] = chosen
		}
	}
	return changed
}

// referenceTypeWithOrigin copies all represented dependencies onto a derived type.
// Rules: rules/memory/arena.md — §§38,44; rules/memory/lifetime_analysis.md — §8.1.
func referenceTypeWithOrigin(target Type, source Type) Type {
	target.ArenaDomainID = source.ArenaDomainID
	target.ReferenceOriginAlternatives = append([]ReferenceOriginAlternative(nil), source.ReferenceOriginAlternatives...)
	target.ReferenceOriginName = source.ReferenceOriginName
	target.ReferenceOriginToken = source.ReferenceOriginToken
	target.ReferenceOriginLocal = source.ReferenceOriginLocal
	target.ReferenceOriginMatchScoped = source.ReferenceOriginMatchScoped
	target.ReferenceOriginStorage = source.ReferenceOriginStorage
	target.ReferenceOriginGeneration = source.ReferenceOriginGeneration
	target.ReferenceOriginDisplayName = source.ReferenceOriginDisplayName
	return target
}

// referenceTypeWithOriginFromExpression retains holder dependencies on a projection.
// Rules: rules/memory/arena.md — §§38,44; rules/memory/lifetime_analysis.md — §8.1.
func (a *Analyzer) referenceTypeWithOriginFromExpression(target Type, expr ast.Expression) Type {
	target.ReferenceOriginAlternatives = a.referenceOriginAlternativesForExpression(expr)
	originName, originToken, originLocal, originStorage, generation := a.referenceOriginForExpression(expr)
	target.ReferenceOriginName = originName
	target.ReferenceOriginToken = originToken
	target.ReferenceOriginLocal = originLocal
	target.ReferenceOriginStorage = originStorage
	target.ReferenceOriginGeneration = generation
	target.ReferenceOriginMatchScoped = a.referenceOriginMatchScopedForExpression(expr)
	return target
}

// storedReferenceType gives the reference stored in part, a field or an element
// of whole, the origin it has when read. What a parameter's part refers to
// belongs to the caller; any other part follows the aggregate that holds it.
// Rules: rules/memory/lifetime_analysis.md — §§ 8.1, 28; rules/memory/borrowing.md — §§ 12-14.
func (a *Analyzer) storedReferenceType(target Type, part ast.Expression, whole ast.Expression) Type {
	if root, ok := borrowRootName(part); ok {
		if _, held := a.callerHeldReferenceOrigin(part, root); held {
			return a.referenceTypeWithOriginFromExpression(target, part)
		}
	}
	return a.referenceTypeWithOriginFromExpression(target, whole)
}

// referenceOriginMatchScopedForExpression identifies represented match-local borrows.
// Rules: rules/memory/lifetime_analysis.md — §8.1.
func (a *Analyzer) referenceOriginMatchScopedForExpression(expr ast.Expression) bool {
	switch value := expr.(type) {
	case *ast.SliceExpression:
		return a.referenceOriginMatchScopedForExpression(value.Left)
	case *ast.RefExpression:
		return a.referenceOriginMatchScopedForExpression(value.Value)
	}
	if origin, ok := a.knownReturnedReferenceOrigin(expr); ok {
		return origin.MatchScoped
	}
	root, ok := borrowRootName(expr)
	if !ok {
		return false
	}
	symbol, ok := a.symbols.lookup(root)
	return ok && typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.ReferenceOriginMatchScoped
}

// referenceOriginForExpression reads the legacy representative for scalar consumers.
// Arena validity checks separately consume referenceOriginAlternatives.
// Rules: rules/memory/reference_model.md — Provenance; rules/memory/arena.md — §§38,44.
func (a *Analyzer) referenceOriginForExpression(expr ast.Expression) (string, lexer.Token, bool, StorageOrigin, int) {
	if tried, ok := expr.(*ast.TryExpression); ok {
		if plan, known := a.resolvedTries[tried]; known && plan.Kind == ResolvedTryHandledResult && len(plan.SuccessType.ReferenceOriginAlternatives) > 0 {
			typ := plan.SuccessType
			return typ.ReferenceOriginName, typ.ReferenceOriginToken, typ.ReferenceOriginLocal, typ.ReferenceOriginStorage, typ.ReferenceOriginGeneration
		}
	}

	switch value := expr.(type) {
	case *ast.SliceExpression:
		return a.referenceOriginForExpression(value.Left)
	case *ast.RefExpression:
		return a.referenceOriginForExpression(value.Value)
	}
	if origin, ok := a.knownReturnedReferenceOrigin(expr); ok {
		dependencies := a.returnedReferenceDependencies(origin)
		if len(dependencies) > 0 {
			d := dependencies[0]
			return d.Name, d.Token, origin.Local, d.Storage, d.Generation
		}
	}
	if static, ok := a.qualifiedStaticRoot(expr); ok {
		return static.Root, static.RootToken, false, StorageOriginStatic, 0
	}
	root, ok := borrowRootName(expr)
	if !ok {
		return "", lexer.Token{}, false, StorageOriginUnknown, 0
	}
	if held, ok := a.callerHeldReferenceOrigin(expr, root); ok {
		return held.Name, held.Token, false, a.symbols.get(root).Storage, a.arenaGenerations[root]
	}
	symbol, ok := a.symbols.lookup(root)
	if !ok {
		return root, expressionToken(expr), true, StorageOriginUnknown, 0
	}
	// Arena reborrows retain the referent's domain/epoch storage. A local
	// holder container records where the holder lives, not that backing.
	if typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.ReferenceOriginStorage == StorageOriginArena && symbol.Type.ReferenceOriginName != "" {
		return symbol.Type.ReferenceOriginName, symbol.Type.ReferenceOriginToken, symbol.Type.ReferenceOriginLocal, StorageOriginArena, symbol.Type.ReferenceOriginGeneration
	}
	// rules/memory/reference_model.md: parameter roots use the symbolic origin
	// seeded by seedParameterReferenceOrigin. The binding is local, while the
	// referenced storage remains caller-owned.
	if origin, exists := a.localRefContainers[root]; exists && !origin.Unknown {
		name, token := origin.Name, origin.Token
		if name == "" {
			name, token = root, symbol.Token
		}
		return name, token, origin.Local, symbol.Storage, a.arenaGenerations[name]
	}
	if typeCarriesReferenceOrigin(symbol.Type) && symbol.Type.ReferenceOriginName != "" {
		return symbol.Type.ReferenceOriginName, symbol.Type.ReferenceOriginToken, symbol.Type.ReferenceOriginLocal, symbol.Type.ReferenceOriginStorage, symbol.Type.ReferenceOriginGeneration
	}
	return symbol.Name, symbol.Token, symbol.Local, symbol.Storage, a.arenaGenerations[symbol.Name]
}

// callerHeldReferenceOrigin is the caller-owned storage that a reference or
// view stored in a part of a parameter refers to. The parameter's own storage
// ends with the call; what its untouched parts refer to does not.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/borrowing.md — §§ 12-14.
func (a *Analyzer) callerHeldReferenceOrigin(expr ast.Expression, root string) (localReferenceOrigin, bool) {
	switch expr.(type) {
	case *ast.MemberExpression, *ast.IndexExpression:
	default:
		return localReferenceOrigin{}, false
	}
	if _, rebound := a.localRefContainers[root]; rebound {
		return localReferenceOrigin{}, false
	}
	return a.parameterContainedReferenceOrigin(expr, root)
}

// qualifiedStaticRoot is the static storage a place expression starts in when
// a type or a module qualifies its name: `Meter.Total`, `lib.Count.Field`.
// Rules: rules/declarations/static.md — §§ 3, 5A, 6-8.
func (a *Analyzer) qualifiedStaticRoot(expr ast.Expression) (Place, bool) {
	for {
		switch value := expr.(type) {
		case *ast.MemberExpression:
			if value == nil {
				return Place{}, false
			}
			if place, ok := a.typeAssociatedStaticPlace(value); ok {
				return place, true
			}
			expr = value.Object
		case *ast.IndexExpression:
			if value == nil {
				return Place{}, false
			}
			expr = value.Left
		default:
			return Place{}, false
		}
	}
}

// typeCarriesReferenceOrigin identifies represented reference and view holders.
// Rules: rules/memory/lifetime_analysis.md — §8.1; rules/collections/collections.md — Slices.
func typeCarriesReferenceOrigin(typ Type) bool {
	return typ.Kind == ReferenceType || typ.Kind == SliceType || typ.Kind == StringViewType
}

// seedParameterReferenceOrigin binds caller-owned provenance and a canonical
// symbolic ArenaDomain before aliases or moves can rename a parameter holder.
// Rules: rules/memory/reference_model.md — Provenance;
// rules/memory/arena.md — §§4.2,44,68(3)-(4).
func (a *Analyzer) seedParameterReferenceOrigin(function Function, param FunctionParameter) {
	if !typeCarriesReferenceOrigin(param.Type) {
		return
	}
	if isArenaReferenceType(param.Type) {
		symbol := a.symbols.get(param.Name)
		symbol.Type.ArenaDomainID = a.newArenaDomainID(param.Token, "parameter")
		a.symbols.set(param.Name, symbol)
	}
	placeType := param.Type
	if param.Type.Kind == ReferenceType && param.Type.Element != nil {
		placeType = *param.Type.Element
	}
	place := Place{
		Root:        param.Name,
		RootToken:   param.Token,
		Type:        placeType,
		Mutable:     param.Type.ReferenceMutable || param.MutableRef,
		Addressable: true,
		RootKind:    PlaceRootParameter,
	}
	// The origin is the caller-owned storage the parameter refers to; keep
	// the parameter's root and storage identity so sub-Places reached through
	// it carry the same facts as the parameter itself (P15-61).
	if root, ok := a.rootPlace(param.Name); ok {
		place.RootID = root.RootID
		place.StorageIdentity = root.StorageIdentity
		place.AddressSpace = root.AddressSpace
	}
	a.localRefContainers[param.Name] = localOriginWithPlaces(localReferenceOrigin{
		Name:    param.Name,
		Token:   param.Token,
		Mutable: param.Type.ReferenceMutable,
	}, []Place{place})
}
