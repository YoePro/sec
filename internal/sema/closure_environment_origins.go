package sema

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// A callable value hides the borrows of its environment: its type names no
// reference. The origins below give the environment a path of its own, so a
// closure keeps what it captured through a binding, an aggregate, and a call
// that returns it.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 8.1, 12-14, 28(3)-(4)
//   - rules/memory/lifetime_analysis.md — §§ 14.7, 28
//   - rules/declarations/lambda-functions.md — §§ 18, 23-24, 43

// closureEnvironmentField names the environment of a callable parameter in a
// symbolic origin: everything the closure passed there holds.
const closureEnvironmentField = "$env"

// genericValueField names the value of a type-parameter type in a symbolic
// origin: whatever the concrete type of the call carries there.
const genericValueField = "$val"

// mayHoldBorrow reports a type whose value can keep a borrow alive: it carries
// a reference, a callable whose environment may, or a value whose concrete
// type a generic body does not know.
// Rules: rules/memory/borrowing.md — §§ 12-14; rules/declarations/lambda-functions.md — § 24.
func mayHoldBorrow(typ Type) bool {
	return typeContainsReference(typ, map[string]bool{}) || typeContainsFunction(typ, map[string]bool{}) || typeContainsGeneric(typ, map[string]bool{})
}

// typeContainsGeneric reports a type parameter stored anywhere in typ.
// Rules: rules/declarations/generics.md — type parameters in generic bodies.
func typeContainsGeneric(typ Type, visiting map[string]bool) bool {
	if typ.Kind == GenericType {
		return true
	}
	identity := typeDeclarationIdentity(typ)
	if identity != "" && visiting[identity] {
		return false
	}
	if identity != "" {
		visiting[identity] = true
		defer delete(visiting, identity)
	}
	if typ.Element != nil && typeContainsGeneric(*typ.Element, visiting) {
		return true
	}
	for _, field := range typ.Fields {
		if typeContainsGeneric(field.Type, visiting) {
			return true
		}
	}
	for _, argument := range typ.TypeArgs {
		if typeContainsGeneric(argument, visiting) {
			return true
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && typeContainsGeneric(*variant.Payload, visiting) {
			return true
		}
	}
	return false
}

// hidesBorrow reports a type whose own spelling does not show what it holds.
// Rules: rules/declarations/lambda-functions.md — § 24; rules/memory/lifetime_analysis.md — § 28.
func hidesBorrow(typ Type) bool {
	return typ.Kind == FunctionType || typ.Kind == GenericType
}

// hiddenField is the projection that names what a value of typ holds.
// Rules: rules/memory/lifetime_analysis.md — § 28.
func hiddenField(typ Type) string {
	if typ.Kind == GenericType {
		return genericValueField
	}
	return closureEnvironmentField
}

// environmentOrigin is the environment of the callable at place, a formal
// parameter or a stored field of one.
// Rules: rules/memory/lifetime_analysis.md — § 28.
func environmentOrigin(place Place) localReferenceOrigin {
	place = clonePlace(place)
	place.Projections = append(place.Projections, PlaceProjection{Kind: PlaceField, Name: hiddenField(place.Type), Token: place.RootToken})
	return localOriginWithPlaces(localReferenceOrigin{Name: place.Root, Token: place.RootToken}, []Place{place})
}

// environmentHeld prefixes what an environment holds. The rest of the path
// names the storage, not the way to it: a program cannot select into an
// environment, and a closure wrapped again in a loop or a recursive call still
// holds the same storage.
const environmentHeld = "$held:"

// holdInEnvironment adds origin, and everything it contains, to the
// environment at prefix.
// Rules: rules/declarations/lambda-functions.md — § 23; rules/memory/borrowing.md — § 8.1(7).
func holdInEnvironment(prefix string, origin localReferenceOrigin, out map[string]localReferenceOrigin) {
	for _, path := range slices.Sorted(maps.Keys(origin.Contained)) {
		holdInEnvironment(prefix, origin.Contained[path], out)
	}
	places := localOriginPlaces(origin)
	if len(places) == 0 && len(origin.Arena) == 0 && (len(origin.Contained) != 0 || origin.Empty || !origin.Unknown && !origin.Local) {
		return
	}
	names := make([]string, 0, len(places)+1)
	for _, place := range places {
		names = append(names, place.String())
	}
	if len(names) == 0 {
		names = append(names, origin.Name)
		for _, storage := range origin.Arena {
			names = append(names, storage.Name+":"+strconv.Itoa(storage.Generation))
		}
	}
	slices.Sort(names)
	key := prefix + "." + environmentHeld + strings.NewReplacer(".", ":", "[", "<", "]", ">").Replace(strings.Join(names, "|"))
	origin = cloneLocalReferenceOrigin(origin)
	origin.Contained = nil
	if earlier, held := out[key]; held {
		origin = mergeLocalReferenceOrigins([]localReferenceOrigin{earlier, origin}, false)
	}
	out[key] = origin
}

// lambdaContainedOrigins lists what the captures of lambda refer to: the
// borrowed Place of a borrow capture, and what a captured reference, aggregate
// or closure already holds.
// Rules: rules/declarations/lambda-functions.md — §§ 18, 23-24; rules/memory/borrowing.md — § 8.1(7).
func (a *Analyzer) lambdaContainedOrigins(lambda *ast.LambdaExpression) map[string]localReferenceOrigin {
	out := map[string]localReferenceOrigin{}
	for _, capture := range a.lambdaBorrowCaptures[lambda] {
		holdInEnvironment("", localReferenceOrigin{
			Name: capture.Name, Token: capture.Token, Local: true, Mutable: capture.Mutable,
			Place: clonePlace(capture.Place), HasPlace: true,
		}, out)
	}
	for _, capture := range lambda.Captures {
		if capture.Name == nil || capture.IsBorrow() {
			continue
		}
		symbol, known := a.symbols.lookup(capture.Name.Value)
		if !known || !mayHoldBorrow(symbol.Type) {
			continue
		}
		if typeCarriesReferenceOrigin(symbol.Type) {
			origin, tracked := a.localRefContainers[symbol.Name]
			if storage := arenaOriginAlternatives(symbol.Type); len(storage) != 0 {
				origin.Arena, tracked = storage, true
			}
			if tracked {
				holdInEnvironment("", origin, out)
			}
			continue
		}
		contents := a.containedReferenceOrigins(capture.Name)
		held := map[string]localReferenceOrigin{}
		holdInEnvironment("", localReferenceOrigin{Contained: contents}, held)
		if freesHeldReferences(symbol.Type, contents) {
			held = markFreedEnvironment(held)
		}
		maps.Copy(out, held)
	}
	return out
}

// splitEnvironmentProjection separates the path of a callable from the
// environment projection that ends it.
// Rules: rules/memory/lifetime_analysis.md — § 28.
func splitEnvironmentProjection(projections []PlaceProjection) ([]PlaceProjection, bool) {
	last := len(projections) - 1
	if last < 0 || projections[last].Kind != PlaceField || projections[last].Name != closureEnvironmentField && projections[last].Name != genericValueField {
		return nil, false
	}
	return projections[:last], true
}

// environmentPrefix is the path of the callable whose environment path names.
// Rules: rules/memory/lifetime_analysis.md — § 28.
func environmentPrefix(path string) string {
	for _, mark := range []string{"." + closureEnvironmentField, "." + genericValueField, "." + environmentHeld} {
		if at := strings.Index(path, mark); at >= 0 {
			return path[:at]
		}
	}
	return path
}

// instantiateEnvironment binds a symbolic closure environment to what the
// caller's closure holds. A callable that borrows nothing adds nothing.
// Rules: rules/memory/borrowing.md — § 28(3); rules/memory/lifetime_analysis.md — § 28.
func (a *Analyzer) instantiateEnvironment(root string, callable []PlaceProjection, args []ast.Expression, receiver ast.Expression, prefix string, value bool, out map[string]localReferenceOrigin) {
	path := ""
	for _, projection := range callable {
		if projection.Kind == PlaceField {
			path += "." + projection.Name
		}
	}
	add := func(argument ast.Expression) {
		if argument == nil {
			return
		}
		if value {
			a.copyHeldValue(path, prefix, argument, out)
			return
		}
		if len(callable) == 0 {
			if origin, direct := a.directReferenceOrigin(argument); direct {
				holdInEnvironment(prefix, origin, out)
			}
		}
		contents := a.referenceContentsForBinding(argument)
		for _, key := range slices.Sorted(maps.Keys(contents)) {
			if strings.HasPrefix(key, path) {
				holdInEnvironment(prefix, contents[key], out)
			}
		}
	}
	switch {
	case root == "$receiver":
		add(receiver)
	case strings.HasPrefix(root, typePackOriginRoot):
		first, err := strconv.Atoi(strings.TrimPrefix(root, typePackOriginRoot))
		for index := first; err == nil && index >= 0 && index < len(args); index++ {
			add(args[index])
		}
	case strings.HasPrefix(root, "$param:"):
		if index, err := strconv.Atoi(strings.TrimPrefix(root, "$param:")); err == nil && index >= 0 && index < len(args) {
			add(args[index])
		}
	}
}

// callableReturnContents lists what a returned value of a type that hides its
// borrows in callables may hold. A value whose contents are not followed may
// hold the environment of every parameter.
// Rules: rules/memory/borrowing.md — § 28(4); rules/memory/lifetime_analysis.md — §§ 14.7, 28.
func (a *Analyzer) callableReturnContents(expr ast.Expression) map[string]localReferenceOrigin {
	contents := a.containedReferenceOrigins(expr)
	if len(contents) != 0 {
		return contents
	}
	switch value := expr.(type) {
	case *ast.LambdaExpression, *ast.Identifier, *ast.CallExpression, *ast.NewExpression, *ast.StructLiteral, *ast.ArrayLiteral, *ast.OkExpression, *ast.ErrExpression:
		return contents
	case *ast.PrefixExpression:
		if value.Operator == "<-" {
			return a.callableReturnContents(value.Right)
		}
	}
	if !a.mayCarryCallableEnvironment(expr) {
		return contents
	}
	function := a.currentFunctionMetadata
	if function.ImplTarget != "" && !function.Static && !function.Initializer {
		contents[".self"] = environmentOrigin(Place{Root: "self", RootToken: function.Token, Addressable: true, RootKind: PlaceRootParameter})
	}
	for _, parameter := range function.Parameters {
		if parameter.Ref || !mayHoldBorrow(parameter.Type) {
			continue
		}
		contents["."+parameter.Name] = environmentOrigin(Place{Root: parameter.Name, RootToken: parameter.Token, Type: parameter.Type, Addressable: true, RootKind: PlaceRootParameter})
	}
	return contents
}

// parameterOriginPlace is the symbolic Place an opaque callee may return from
// a parameter: its referent, or the environment of a callable in it.
// Rules: rules/memory/borrowing.md — § 28(3)-(4).
func parameterOriginPlace(root string, parameter FunctionParameter, mutable bool) (Place, bool) {
	place := Place{Root: root, Addressable: true, Mutable: mutable}
	if parameter.Ref || typeContainsReference(parameter.Type, map[string]bool{}) {
		return place, true
	}
	if !typeContainsFunction(parameter.Type, map[string]bool{}) {
		return Place{}, false
	}
	place.Projections = []PlaceProjection{{Kind: PlaceField, Name: closureEnvironmentField}}
	return place, true
}

// instantiateHeldEnvironment binds a returned environment entry that names
// only environments of the callee's parameters. It reports false for every
// other entry, which names storage.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/borrowing.md — § 28(3).
func (a *Analyzer) instantiateHeldEnvironment(path string, entry localReferenceOrigin, args []ast.Expression, receiver ast.Expression, out map[string]localReferenceOrigin) bool {
	places := localOriginPlaces(entry)
	if len(places) == 0 || entry.Unknown {
		return false
	}
	for _, place := range places {
		if _, held := splitEnvironmentProjection(place.Projections); !held {
			return false
		}
	}
	for _, place := range places {
		callable, _ := splitEnvironmentProjection(place.Projections)
		value := strings.HasSuffix(path, "."+genericValueField)
		a.instantiateEnvironment(place.Root, callable, args, receiver, environmentPrefix(path), value, out)
	}
	return true
}

// copyHeldValue gives the returned value at prefix what the argument carries
// at path, under the same paths: the callee returned that value itself.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/borrowing.md — §§ 12-14.
func (a *Analyzer) copyHeldValue(path, prefix string, argument ast.Expression, out map[string]localReferenceOrigin) {
	add := func(key string, origin localReferenceOrigin) {
		if earlier, held := out[key]; held {
			origin = mergeLocalReferenceOrigins([]localReferenceOrigin{earlier, origin}, false)
		}
		out[key] = origin
	}
	if path == "" {
		if origin, direct := a.directReferenceOrigin(argument); direct {
			add(prefix, origin)
		}
	}
	contents := a.referenceContentsForBinding(argument)
	for _, key := range slices.Sorted(maps.Keys(contents)) {
		if rest, inside := strings.CutPrefix(key, path); inside {
			add(prefix+rest, contents[key])
		}
	}
}

// joinReturnedValue lifts the origin of a returned value that is a reference
// itself, which a generic callee returned as a value of its type parameter.
// Rules: rules/memory/lifetime_analysis.md — § 28.
func joinReturnedValue(result localReferenceOrigin) localReferenceOrigin {
	direct, returned := result.Contained[""]
	if !returned {
		return result
	}
	delete(result.Contained, "")
	direct = cloneLocalReferenceOrigin(direct)
	if len(direct.Contained) == 0 {
		direct.Contained = result.Contained
	}
	return direct
}

// localEnvironmentOrigin finds local storage that a value refers to only
// through the environment of a callable inside it.
// Rules: rules/declarations/lambda-functions.md — § 24; rules/memory/lifetime_analysis.md — §§ 12.1, 14.
func (a *Analyzer) localEnvironmentOrigin(expr ast.Expression) (string, lexer.Token, bool) {
	typ, known := a.expressionTypes[expr]
	if !known || typeContainsReference(typ, map[string]bool{}) || !mayHoldBorrow(typ) {
		return "", lexer.Token{}, false
	}
	for _, origin := range heldOrigins(a.containedReferenceOrigins(expr)) {
		if origin.Local {
			return origin.Name, origin.Token, true
		}
	}
	return "", lexer.Token{}, false
}
