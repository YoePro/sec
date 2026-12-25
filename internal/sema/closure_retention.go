package sema

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"sec/internal/ast"
)

// environmentStore is one closure a function keeps: the environment of the
// parameter Source ends up in storage the caller reaches through Dest. Roots
// are spelled as in a return origin; staticStoreRoot is static storage.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/declarations/lambda-functions.md — § 24.
type environmentStore struct{ Source, Dest string }

const staticStoreRoot = "$static"

// formalRoot spells a parameter or the receiver of the current function the
// way its callers bind it.
// Rules: rules/memory/lifetime_analysis.md — § 28 "Separate compilation and summaries".
func (a *Analyzer) formalRoot(name string) (string, bool) {
	function := a.currentFunctionMetadata
	for index, parameter := range function.Parameters {
		if parameter.Name == name {
			return "$param:" + strconv.Itoa(index), true
		}
	}
	return "$receiver", name == "self" && function.ImplTarget != "" && !function.Static
}

// mutableStoreRoots lists the caller storage a function can store a closure in
// as far as its signature tells.
// Rules: rules/memory/borrowing.md — § 28(3)-(4); rules/memory/references.md — § 7.
func mutableStoreRoots(function Function) []string {
	var roots []string
	if !function.Static && function.ReceiverMutable {
		roots = append(roots, "$receiver")
	}
	for index, parameter := range function.Parameters {
		typ := parameter.Type
		if typ.Kind == ReferenceType && typ.Element != nil {
			if !typ.ReferenceMutable && !parameter.MutableRef {
				continue
			}
			typ = *typ.Element
		} else if !parameter.MutableRef {
			continue
		}
		if typ.Kind == InterfaceType || typeContainsFunction(typ, map[string]bool{}) || typeContainsGeneric(typ, map[string]bool{}) {
			roots = append(roots, "$param:"+strconv.Itoa(index))
		}
	}
	return roots
}

// noteEnvironmentStore accepts the store of a callable parameter in storage of
// the caller and records it: what its environment borrows belongs to the
// caller, which checks it where it passes the closure. A destination that is
// no single formal may be any storage the signature lets the function change.
// Rules: rules/declarations/lambda-functions.md — § 24; rules/memory/borrowing.md — § 28(3);
// rules/memory/lifetime_analysis.md — § 28.
func (a *Analyzer) noteEnvironmentStore(origin localReferenceOrigin, destination Place) bool {
	places := localOriginPlaces(origin)
	if len(places) == 0 || origin.Unknown {
		return false
	}
	for _, place := range places {
		if _, held := splitEnvironmentProjection(place.Projections); !held {
			return false
		}
	}
	if a.currentEnvironmentStores == nil {
		return true
	}
	var dests []string
	for _, place := range placeOriginAlternatives(destination) {
		if place.RootKind == PlaceRootStatic {
			dests = append(dests, staticStoreRoot)
		} else if root, formal := a.formalRoot(place.Root); formal {
			dests = append(dests, root)
		} else {
			dests = append(dests, mutableStoreRoots(a.currentFunctionMetadata)...)
		}
	}
	for _, place := range places {
		source, formal := a.formalRoot(place.Root)
		if !formal {
			continue
		}
		for _, dest := range dests {
			if source != dest {
				a.currentEnvironmentStores[environmentStore{source, dest}] = true
			}
		}
	}
	return true
}

// sortedEnvironmentStores orders a set of stores for a summary.
// Rules: rules/compiler/compiler_analysis.md — § 14(2).
func sortedEnvironmentStores(stores map[environmentStore]bool) []environmentStore {
	return slices.SortedFunc(maps.Keys(stores), func(left, right environmentStore) int {
		if order := strings.Compare(left.Source, right.Source); order != 0 {
			return order
		}
		return strings.Compare(left.Dest, right.Dest)
	})
}

// opaqueEnvironmentStores is the summary of a callee without a known body: it
// may keep every closure it receives in all storage it can change.
// Rules: rules/memory/borrowing.md — § 28(4); rules/memory/lifetime_analysis.md — §§ 14.7, 28.
func opaqueEnvironmentStores(function Function) []environmentStore {
	stores := map[environmentStore]bool{}
	for _, dest := range mutableStoreRoots(function) {
		for index, parameter := range function.Parameters {
			source := "$param:" + strconv.Itoa(index)
			if source != dest && !parameter.Ref && !parameter.MutableRef && typeContainsFunction(parameter.Type, map[string]bool{}) {
				stores[environmentStore{source, dest}] = true
			}
		}
	}
	return sortedEnvironmentStores(stores)
}

// retainsClosures reports a function whose stores a caller must know: it
// receives a closure, or a value that may be one, that it can keep.
// Rules: rules/memory/lifetime_analysis.md — § 28 "Separate compilation and summaries".
func retainsClosures(function Function) bool {
	for _, root := range mutableStoreRoots(function) {
		if root != "$receiver" {
			return true
		}
	}
	for _, parameter := range function.Parameters {
		if typeContainsFunction(parameter.Type, map[string]bool{}) || typeContainsGeneric(parameter.Type, map[string]bool{}) {
			return true
		}
	}
	return false
}

// applyEnvironmentStores applies what a call keeps: the storage the callee
// puts a closure in becomes a holder of everything the closure borrows, and
// storage that outlives this invocation accepts only a closure that does too.
// It reports a rejected call.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 8.1(7), 12-14, 28(3)-(4)
//   - rules/memory/lifetime_analysis.md — §§ 12.1, 14.7, 28
//   - rules/declarations/lambda-functions.md — §§ 23-24
func (a *Analyzer) applyEnvironmentStores(call *ast.CallExpression, function Function, receiver ast.Expression, args []ast.Expression) bool {
	if function.Initializer {
		return false
	}
	if receiver == nil && function.ImplTarget != "" && !function.Static {
		receiver = &ast.Identifier{Token: call.Token, Value: "self"}
	}
	bound := func(root string) ast.Expression {
		if root == "$receiver" {
			return receiver
		}
		index, err := strconv.Atoi(strings.TrimPrefix(root, "$param:"))
		if err != nil || index < 0 || index >= len(args) {
			return nil
		}
		return args[index]
	}
	for _, store := range function.EnvironmentStores {
		source := bound(store.Source)
		if source == nil {
			continue
		}
		held := map[string]localReferenceOrigin{}
		a.instantiateEnvironment(store.Source, nil, args, receiver, "", false, held)
		if len(held) == 0 {
			continue
		}
		if store.Dest == staticStoreRoot {
			if a.checkStoredOrigins(source, source, heldOrigins(held), Place{Root: function.Name, RootKind: PlaceRootStatic}) {
				return true
			}
			continue
		}
		if a.keepEnvironment(bound(store.Dest), source, held) {
			return true
		}
	}
	return false
}

// heldOrigins lists the contents of an environment in path order.
// Rules: rules/compiler/compiler_analysis.md — § 14(2).
func heldOrigins(held map[string]localReferenceOrigin) []localReferenceOrigin {
	origins := make([]localReferenceOrigin, 0, len(held))
	for _, path := range slices.Sorted(maps.Keys(held)) {
		origins = append(origins, held[path])
	}
	return origins
}

// keepEnvironment stores what source holds in the storage target lends. It
// reports a rejected store.
// Rules: rules/memory/borrowing.md — §§ 8.1(7), 12-14; rules/memory/references.md — §§ 7, 10.
func (a *Analyzer) keepEnvironment(target, source ast.Expression, held map[string]localReferenceOrigin) bool {
	if target == nil {
		return false
	}
	target = explicitMoveSource(target)
	if reference, lends := target.(*ast.RefExpression); lends {
		target = reference.Value
	}
	var places []Place
	if typ, known := a.expressionTypes[target]; known && typeCarriesReferenceOrigin(typ) {
		if origin, tracked := a.directReferenceOrigin(target); tracked {
			places = localOriginPlaces(origin)
		}
	}
	if len(places) == 0 {
		place, resolved := a.resolvePlace(target)
		if !resolved {
			return false
		}
		places = placeOriginAlternatives(place)
	}
	for _, place := range places {
		if a.keepInPlace(target, source, place, held) {
			return true
		}
	}
	return false
}

// keepInPlace stores what source holds in one place. It reports a rejected
// store.
// Rules: rules/memory/borrowing.md — §§ 8.1(7), 12-14; rules/memory/references.md — §§ 7, 10.
func (a *Analyzer) keepInPlace(target, source ast.Expression, place Place, held map[string]localReferenceOrigin) bool {
	building := place.Root == "self" && a.currentFunctionMetadata.Initializer
	if !building && a.externallyReachable(place) {
		if a.checkStoredOrigins(target, source, heldOrigins(held), place) {
			return true
		}
		return false
	}
	symbol, known := a.symbols.lookup(place.Root)
	if !building && (!known || !symbol.Local) {
		return false
	}
	if !building {
		a.bindBorrowHoldersFromExpression(source, place.Root)
	}
	a.holdStoredEnvironment(place, held)
	return false
}

// holdStoredEnvironment adds held to every callable stored in place: the
// summary names the storage a callee writes, not the field.
// Rules: rules/memory/lifetime_analysis.md — §§ 14, 28.
func (a *Analyzer) holdStoredEnvironment(place Place, held map[string]localReferenceOrigin) {
	container := cloneLocalReferenceOrigin(a.localRefContainers[place.Root])
	if container.Contained == nil {
		container.Contained = map[string]localReferenceOrigin{}
	}
	path := ""
	for _, projection := range place.Projections {
		switch projection.Kind {
		case PlaceField:
			path += "." + projection.Name
		case PlaceIndex:
			path += "[*]"
		}
	}
	for _, callable := range callablePaths(place.Type, path, map[string]bool{}) {
		for _, origin := range heldOrigins(held) {
			holdInEnvironment(callable, origin, container.Contained)
		}
	}
	recomputeContainedOriginSummary(&container)
	a.localRefContainers[place.Root] = container
}

// callablePaths lists the paths below which typ stores a callable or a value
// that may be one. Contents that have no path of their own use the nearest.
// Rules: rules/memory/lifetime_analysis.md — § 14.
func callablePaths(typ Type, path string, visiting map[string]bool) []string {
	identity := typeDeclarationIdentity(typ)
	if typ.Kind != StructType || identity != "" && visiting[identity] {
		return []string{path}
	}
	if identity != "" {
		visiting[identity] = true
		defer delete(visiting, identity)
	}
	var paths []string
	for _, field := range typ.Fields {
		if typeContainsFunction(field.Type, map[string]bool{}) || typeContainsGeneric(field.Type, map[string]bool{}) {
			paths = append(paths, callablePaths(field.Type, path+"."+field.Name, visiting)...)
		}
	}
	if len(paths) == 0 {
		return []string{path}
	}
	return paths
}

// keepInCalledEnvironment treats storage a called closure captured mutably as
// storage that may keep every closure the call passes.
// Rules: rules/memory/borrowing.md — § 28(4); rules/declarations/lambda-functions.md — §§ 23-24.
func (a *Analyzer) keepInCalledEnvironment(callee ast.Expression, function Function, args []ast.Expression) bool {
	captured := a.referenceContentsForBinding(callee)
	for index, parameter := range function.Parameters {
		if index >= len(args) || !typeContainsFunction(parameter.Type, map[string]bool{}) {
			continue
		}
		held := map[string]localReferenceOrigin{}
		a.instantiateEnvironment("$param:"+strconv.Itoa(index), nil, args, nil, "", false, held)
		if len(held) == 0 {
			continue
		}
		for _, origin := range heldOrigins(captured) {
			if !origin.Mutable {
				continue
			}
			for _, place := range localOriginPlaces(origin) {
				if mayHoldBorrow(place.Type) && a.keepInPlace(callee, args[index], place, held) {
					return true
				}
			}
		}
	}
	return false
}
