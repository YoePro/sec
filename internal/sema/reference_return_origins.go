package sema

import (
	"sec/internal/ast"
	"sort"
	"strconv"
	"strings"
)

// symbolizeFunctionReturnOrigin retains caller-relative Place/range facts for
// direct and contained returned references, rejecting unavailable local roots.
// Rules: rules/memory/lifetime_analysis.md — §28; rules/mlir/packages/sec-mlir-dialect_package16.md — §§66–67.
func (a *Analyzer) symbolizeFunctionReturnOrigin(origin localReferenceOrigin) localReferenceOrigin {
	origin = cloneLocalReferenceOrigin(origin)
	places := localOriginPlaces(origin)
	symbolic := make([]Place, 0, len(places))
	unknown := origin.Unknown
	for _, place := range places {
		root, ok := a.symbolicFunctionOriginRoot(place.Root)
		if !ok {
			unknown = true
			continue
		}
		place.Root = root
		symbolic = append(symbolic, place)
	}
	origin = localOriginWithPlaces(origin, symbolic)
	origin.Local = false
	origin.MatchScoped = false
	a.symbolizeReturnedArenas(&origin)
	origin.Unknown = origin.Unknown || unknown
	origin.Ambiguous = origin.Ambiguous || origin.Unknown
	for path, child := range origin.Contained {
		origin.Contained[path] = a.symbolizeFunctionReturnOrigin(child)
		if origin.Contained[path].Unknown {
			origin.Unknown = true
			origin.Ambiguous = true
		}
	}
	return origin
}

// symbolicFunctionOriginRoot binds a source root to its formal parameter,
// receiver or static-storage role; local roots never gain return permission.
// Rules: rules/memory/lifetime_analysis.md — §28; rules/mlir/packages/sec-mlir-dialect_package16.md — §§66–67.
func (a *Analyzer) symbolicFunctionOriginRoot(root string) (string, bool) {
	function := a.currentFunctionMetadata
	for index, param := range function.Parameters {
		if param.Name == root {
			// A pack parameter names every expanded position (functions.md §38A(8)(3)).
			if param.Variadic {
				return typePackOriginRoot + strconv.Itoa(index), true
			}
			return "$param:" + strconv.Itoa(index), true
		}
	}
	if root == "self" && function.ImplTarget != "" {
		return "$receiver", true
	}
	if symbol, exists := a.symbols.lookup(root); exists && !symbol.Local {
		return staticOriginRoot(symbol.Module, root), true
	}
	// `lib.Count`: another module's storage under its qualified name.
	if dot := strings.LastIndex(root, "."); dot > 0 {
		if _, exists := a.moduleVariables[root[:dot]][root[dot+1:]]; exists {
			return staticOriginRoot(root[:dot], root[dot+1:]), true
		}
	}
	return "", false
}

// staticOriginRoot is the symbolic root of a module-level static in a returned
// origin: the module that declares it, when known, and its name.
// Rules: rules/declarations/static.md — §§ 3, 5A; rules/memory/lifetime_analysis.md — § 28.
func staticOriginRoot(module, name string) string {
	if module == "" {
		return "$static:" + name
	}
	return "$static:" + module + "::" + name
}

// splitStaticOriginRoot reads the module and the name of a static root.
// Rules: rules/memory/lifetime_analysis.md — § 28.
func splitStaticOriginRoot(root string) (module, name string) {
	root = strings.TrimPrefix(root, "$static:")
	if module, name, qualified := strings.Cut(root, "::"); qualified {
		return module, name
	}
	return "", root
}

// instantiateFunctionReturnOrigin binds returned origins to this call's actual
// storage, preserving exact static composition and conservative dynamic ranges.
// Rules: rules/memory/lifetime_analysis.md — §28; rules/mlir/packages/sec-mlir-dialect_package16.md — §§39–43,66–69.
func (a *Analyzer) instantiateFunctionReturnOrigin(summary localReferenceOrigin, args []ast.Expression, receiver ast.Expression, site ast.Expression) localReferenceOrigin {
	return a.instantiateReturnOriginAt(summary, args, receiver, site, "")
}

// packPlaceCandidates names the arguments a returned place of a variadic
// parameter may come from. A constant position before any argument spread is one
// argument. A position at or after a spread can be any later argument, since the
// spread fills an unknown number of positions, and an index known only at run
// time can be any argument of the pack. Other places stand for themselves.
// Rules: rules/declarations/spread.md — argument spread; rules/memory/lifetime_analysis.md — §28.
func packPlaceCandidates(symbolic Place, args []ast.Expression) []Place {
	text, packed := strings.CutPrefix(symbolic.Root, typePackOriginRoot)
	if !packed || len(symbolic.Projections) == 0 || symbolic.Projections[0].Kind != PlaceIndex {
		return []Place{symbolic}
	}
	first, err := strconv.Atoi(text)
	if err != nil || first < 0 || first >= len(args) {
		return []Place{symbolic}
	}
	last := len(args) - 1
	if position, constant := packPosition(symbolic.Projections); constant {
		selected := first + position
		for index := first; index <= last && index <= selected; index++ {
			if _, spread := args[index].(*ast.SpreadExpression); spread {
				first = index
				break
			}
			if index == selected {
				first, last = index, index
			}
		}
	}
	candidates := make([]Place, 0, last-first+1)
	for index := first; index <= last; index++ {
		candidate := clonePlace(symbolic)
		candidate.Root = "$param:" + strconv.Itoa(index)
		candidate.Projections = candidate.Projections[1:]
		candidates = append(candidates, candidate)
	}
	return candidates
}

// instantiateReturnOriginAt also binds contained origins, using the result path
// to distinguish independent runtime ranges from different aggregate fields.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§26–28,66–67.
func (a *Analyzer) instantiateReturnOriginAt(summary localReferenceOrigin, args []ast.Expression, receiver ast.Expression, site ast.Expression, path string) localReferenceOrigin {
	summary = cloneLocalReferenceOrigin(summary)
	places := []Place{}
	for _, symbolic := range localOriginPlaces(summary) {
		places = append(places, packPlaceCandidates(symbolic, args)...)
	}
	instantiatedPlaces := []Place{}
	actualOrigins := []localReferenceOrigin{}
	unknown := summary.Unknown
	empty := 0
	environment := map[string]localReferenceOrigin{}
	for _, symbolic := range places {
		if callable, held := splitEnvironmentProjection(symbolic.Projections); held {
			a.instantiateEnvironment(symbolic.Root, callable, args, receiver, "", false, environment)
			continue
		}
		root, projections := symbolic.Root, symbolic.Projections
		if a.emptyArgument(root, projections, args) {
			empty++
			continue
		}
		actual, ok := a.actualOriginForSummaryRoot(root, args, receiver)
		if !ok || actual.Unknown {
			unknown = true
			continue
		}
		if len(actual.Contained) > 0 {
			selectedOrigin, suffix, selected := returnedContainedOrigin(actual, projections)
			if selected {
				actual, projections = selectedOrigin, suffix
				if actual.Unknown {
					unknown = true
					continue
				}
			} else if len(localOriginPlaces(actual)) == 0 {
				unknown = true
				continue
			}
		}
		actualOrigins = append(actualOrigins, actual)
		for _, base := range localOriginPlaces(actual) {
			base = a.composeReturnedOriginPlace(base, projections, site, path)
			instantiatedPlaces = append(instantiatedPlaces, base)
		}
	}
	result := localReferenceOrigin{Unknown: unknown, Ambiguous: unknown, Mutable: summary.Mutable, Empty: summary.Empty || empty != 0 && empty == len(places)}
	for _, actual := range actualOrigins {
		if actual.Local && !result.Local {
			result.Local, result.Name, result.Token = true, actual.Name, actual.Token
		}
		if actual.MatchScoped && !result.MatchScoped {
			result.MatchScoped = true
			if result.Name == "" {
				result.Name, result.Token = actual.Name, actual.Token
			}
		}
	}
	result = localOriginWithPlaces(result, instantiatedPlaces)
	a.instantiateReturnedArenas(&result, summary, actualOrigins, args, receiver)
	result.Unknown = result.Unknown || unknown
	result.Ambiguous = result.Ambiguous || result.Unknown
	if len(environment) != 0 && len(summary.Contained) == 0 {
		result.Contained = environment
		if len(instantiatedPlaces) == 0 {
			recomputeContainedOriginSummary(&result)
		}
	}
	if len(summary.Contained) > 0 {
		result.Contained = make(map[string]localReferenceOrigin, len(summary.Contained))
		paths := make([]string, 0, len(summary.Contained))
		for key := range summary.Contained {
			paths = append(paths, key)
		}
		sort.Strings(paths)
		for _, pathKey := range paths {
			child := summary.Contained[pathKey]
			if a.instantiateHeldEnvironment(pathKey, child, args, receiver, result.Contained) {
				continue
			}
			result.Contained[pathKey] = a.instantiateReturnOriginAt(child, args, receiver, site, path+"/"+pathKey)
		}
		if len(places) == 0 {
			recomputeContainedOriginSummary(&result)
			for _, child := range result.Contained {
				if child.Unknown {
					result.Unknown = true
					result.Ambiguous = true
				}
			}
		}
	}
	return joinReturnedValue(result)
}

// emptyArgument reports that the result depends on what a by-value argument
// carries, and that the argument carries no reference. What a reference
// parameter refers to is the argument's own storage and is never empty.
// Rules: rules/memory/lifetime_analysis.md — §§ 14, 28; rules/memory/borrowing.md — §§ 12-14.
func (a *Analyzer) emptyArgument(root string, projections []PlaceProjection, args []ast.Expression) bool {
	position, isParameter := strings.CutPrefix(root, "$param:")
	if !isParameter || len(projections) == 0 || projections[0].Kind == PlaceDereference {
		return false
	}
	index, err := strconv.Atoi(position)
	return err == nil && index >= 0 && index < len(args) && a.refersToNothing(args[index])
}

// typePackOriginRoot is the symbolic root of a variadic parameter; its index is
// where the expanded arguments begin at a call.
const typePackOriginRoot = "$pack:"

// actualPackOrigin joins the finite caller-side origins of every expanded position.
// Rules: rules/declarations/functions.md §38A(8)(3); correction MD-119 §5(3).
func (a *Analyzer) actualPackOrigin(root string, args []ast.Expression) (localReferenceOrigin, bool) {
	index, err := strconv.Atoi(strings.TrimPrefix(root, typePackOriginRoot))
	if err != nil || index < 0 {
		return localReferenceOrigin{Unknown: true, Ambiguous: true}, false
	}
	origins := []localReferenceOrigin{}
	for position := index; position < len(args); position++ {
		origin, known := a.actualOriginForSummaryRoot("$param:"+strconv.Itoa(position), args, nil)
		if !known {
			return origin, false
		}
		origins = append(origins, origin)
	}
	return mergeLocalReferenceOrigins(origins, false), true
}

// actualOriginForSummaryRoot reads existing argument/receiver provenance and
// preserves Unknown when no verified caller relation is available.
// Rules: rules/memory/lifetime_analysis.md — §28; rules/mlir/packages/sec-mlir-dialect_package16.md — §§66–67.
func (a *Analyzer) actualOriginForSummaryRoot(root string, args []ast.Expression, receiver ast.Expression) (localReferenceOrigin, bool) {
	if strings.HasPrefix(root, typePackOriginRoot) {
		return a.actualPackOrigin(root, args)
	}
	if strings.HasPrefix(root, forwardedPackRoot) && a.forwardedPack != nil {
		return a.forwardedOrigin(root), true
	}
	if strings.HasPrefix(root, "$param:") {
		index, err := strconv.Atoi(strings.TrimPrefix(root, "$param:"))
		if err != nil || index < 0 || index >= len(args) {
			return localReferenceOrigin{Unknown: true, Ambiguous: true}, false
		}
		argument := args[index]
		if spread, spreading := argument.(*ast.SpreadExpression); spreading {
			argument = spread.Value
		}
		if origin, ok := a.directReferenceOrigin(argument); ok {
			origin.Contained = a.referenceContentsForBinding(argument)
			return origin, true
		}
		contained := a.referenceContentsForBinding(argument)
		if len(contained) > 0 {
			return localReferenceOrigin{Contained: contained}, true
		}
		if root, temporary := a.temporaryPathRoot(argument); temporary {
			// MD-076: the borrow of a fresh temporary argument.
			return a.temporaryArgumentOrigin(root), true
		}
		if argumentType, typed := a.expressionTypes[argument]; typed && !typeCarriesReferenceOrigin(argumentType) {
			// An owned Place implicitly borrowed for a ref/ref mut parameter
			// (borrowing.md § 15.2) is the origin, exactly as for a receiver.
			if place, ok := a.resolvePlace(argument); ok {
				name, token, local, _, _ := a.referenceOriginForExpression(argument)
				origin := localOriginWithPlaces(localReferenceOrigin{Name: name, Token: token, Local: local}, placeOriginAlternatives(place))
				origin.Contained = a.referenceContentsForBinding(argument)
				return origin, true
			}
		}
		return localReferenceOrigin{Unknown: true, Ambiguous: true}, false
	}
	if root == "$receiver" {
		if receiver == nil {
			return localReferenceOrigin{Unknown: true, Ambiguous: true}, false
		}
		if origin, ok := a.directReferenceOrigin(receiver); ok {
			origin.Contained = a.referenceContentsForBinding(receiver)
			return origin, true
		}
		place, ok := a.resolvePlace(receiver)
		if !ok {
			if root, temporary := a.temporaryPathRoot(receiver); temporary {
				// MD-076: the borrow of a fresh temporary receiver.
				return a.temporaryArgumentOrigin(root), true
			}
			return localReferenceOrigin{Unknown: true, Ambiguous: true}, false
		}
		name, token, local, _, _ := a.referenceOriginForExpression(receiver)
		origin := localOriginWithPlaces(localReferenceOrigin{Name: name, Token: token, Local: local}, placeOriginAlternatives(place))
		origin.Contained = a.referenceContentsForBinding(receiver)
		return origin, true
	}
	if strings.HasPrefix(root, "$static:") {
		module, name := splitStaticOriginRoot(root)
		if variable, exists := a.moduleVariables[module][name]; exists && module != a.currentModule {
			// The callee's module owns the static; a binding of the same name
			// here is another one. The root is spelled as a qualified use is.
			qualified := module + "." + name
			return localOriginWithPlaces(localReferenceOrigin{Name: qualified}, []Place{a.symbolRootPlace(qualified, variable)}), true
		}
		place, ok := a.rootPlace(name)
		if !ok {
			place = Place{Root: name, Addressable: true}
		}
		return localOriginWithPlaces(localReferenceOrigin{Name: name}, []Place{place}), true
	}
	return localReferenceOrigin{Unknown: true, Ambiguous: true}, false
}
