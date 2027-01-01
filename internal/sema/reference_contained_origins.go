package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sort"
	"strconv"
	"strings"
)

// containedOriginForAccess reads field-sensitive reference contents. A formal
// aggregate's untouched reference field denotes caller-provided referent storage,
// not the lifetime of the callee's by-value aggregate holder.
// Rules: rules/memory/borrowing.md — §§12–14; rules/memory/lifetime_analysis.md — §28;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§66–67.
func (a *Analyzer) containedOriginForAccess(expr ast.Expression) (localReferenceOrigin, bool) {
	root, path, ok := a.aggregateAccessPath(expr)
	if !ok {
		return a.producedPartOrigin(expr)
	}
	if path == "" {
		return localReferenceOrigin{}, false
	}
	container, ok := a.localRefContainers[root]
	if !ok || len(container.Contained) == 0 {
		return a.parameterContainedReferenceOrigin(expr, root)
	}
	origins := make([]localReferenceOrigin, 0, 1)
	keys := make([]string, 0, len(container.Contained))
	for key := range container.Contained {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, candidate := range keys {
		if containedPathMatches(path, candidate) {
			origins = append(origins, container.Contained[candidate])
		}
	}
	if len(origins) == 0 {
		return a.parameterContainedReferenceOrigin(expr, root)
	}
	origin := mergeLocalReferenceOrigins(origins, false)
	if part, _ := selectContents(container.Contained, path); origin.Empty && len(part.Contained) != 0 {
		// The part names no reference itself, but a callable in it holds some.
		return part, true
	}
	return origin, true
}

// producedPartOrigin selects what a field or an element read directly from a
// produced aggregate depends on: `Wrap(ref x).Item` borrows x as the named
// aggregate would.
// Rules: rules/memory/lifetime_analysis.md — §§ 14, 28; rules/memory/borrowing.md — §§ 12-14, 15.3.
func (a *Analyzer) producedPartOrigin(expr ast.Expression) (localReferenceOrigin, bool) {
	path := ""
	for {
		switch part := expr.(type) {
		case *ast.MemberExpression:
			if part.Property == nil {
				return localReferenceOrigin{}, false
			}
			path = "." + part.Property.Value + path
			expr = part.Object
			continue
		case *ast.IndexExpression:
			index := "*"
			if value, constant := a.integerConstantValue(part.Index); constant {
				index = value.String()
			}
			path = "[" + index + "]" + path
			expr = part.Left
			continue
		case *ast.CallExpression, *ast.NewExpression, *ast.TryExpression, *ast.MatchExpression, *ast.StructLiteral, *ast.ArrayLiteral:
			if path == "" {
				return localReferenceOrigin{}, false
			}
			return selectContents(a.containedReferenceOrigins(expr), path)
		}
		return localReferenceOrigin{}, false
	}
}

// parameterContainedReferenceOrigin records a symbolic caller-owned reference
// field only for an actual formal parameter. No local aggregate or ordinary
// owned field gains escape permission from this fallback.
// Rules: rules/memory/lifetime_analysis.md — §28; rules/memory/borrowing.md — §§12–14;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§66–67.
func (a *Analyzer) parameterContainedReferenceOrigin(expr ast.Expression, root string) (localReferenceOrigin, bool) {
	symbol, ok := a.symbols.lookup(root)
	if !ok || !symbol.Parameter {
		return localReferenceOrigin{}, false
	}
	place, ok := a.resolvePlace(expr)
	if !ok || !typeCarriesReferenceOrigin(place.Type) {
		return localReferenceOrigin{}, false
	}
	mutable := place.Type.ReferenceMutable
	// This is a reference carried by the parameter's field, not a borrow
	// of that field's holder. Keep the extra authority boundary so another
	// field of the parameter cannot be assumed to share its referent lifetime.
	if place.Type.Kind == ReferenceType && place.Type.Element != nil {
		place.Projections = append(place.Projections, PlaceProjection{Kind: PlaceDereference, Token: expressionToken(expr)})
		place.Type = *place.Type.Element
		place.RootKind = PlaceRootDeref
	}
	return localOriginWithPlaces(localReferenceOrigin{Name: root, Token: symbol.Token, Mutable: mutable}, []Place{place}), true
}

// parameterFieldOrigins lists the caller-owned reference each stored field of
// an aggregate parameter carries, so a value moved or copied out of the
// parameter keeps them.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/borrowing.md — §§ 12-14.
func (a *Analyzer) parameterFieldOrigins(place Place, path string, out map[string]localReferenceOrigin) {
	part := func(below Place, path string) {
		switch {
		case below.Type.Kind == StringViewType, below.Type.Kind == ReferenceType && below.Type.Element != nil:
			out[path] = parameterReferenceOrigin(below)
		case hidesBorrow(below.Type):
			out[path+"."+hiddenField(below.Type)] = environmentOrigin(below)
		case holdsNamedParts(below.Type):
			a.parameterFieldOrigins(below, path, out)
		}
	}
	fields := func(place Place, path string, fields []StructField) {
		for _, field := range fields {
			below := clonePlace(place)
			below.Projections = append(below.Projections, PlaceProjection{Kind: PlaceField, Name: field.Name, Token: place.RootToken})
			below.Type = field.Type
			part(below, path+"."+field.Name)
		}
	}
	fields(place, path, place.Type.Fields)
	for _, variant := range place.Type.UnionVariants {
		payload := Type{Kind: StructType, Fields: variant.PayloadFields}
		if variant.Payload != nil {
			payload = *variant.Payload
		}
		below := unionPayloadPlace(place, variant.Name, payload, place.RootToken)
		if len(variant.PayloadFields) != 0 {
			fields(below, path+"."+variant.Name, variant.PayloadFields)
		} else if variant.Payload != nil {
			part(below, path+"."+variant.Name)
		}
	}
}

// holdsNamedParts reports a type whose references lie at field or variant
// paths, so that each can be named on its own.
// Rules: rules/memory/borrowing.md — §§ 12-14; rules/memory/lifetime_analysis.md — § 14.
func holdsNamedParts(typ Type) bool {
	return typ.Kind == StructType || typ.Kind == UnionType && mayHoldBorrow(typ)
}

// parameterReferenceOrigin names what the reference or text view stored at
// place, a part of a parameter, refers to. A reference denotes its referent;
// a view has no complete referent Place and stands for its own source.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/borrowing.md — §§ 5.5, 12-14.
func parameterReferenceOrigin(place Place) localReferenceOrigin {
	place = clonePlace(place)
	mutable := place.Type.ReferenceMutable
	if place.Type.Kind == ReferenceType && place.Type.Element != nil {
		place.Projections = append(place.Projections, PlaceProjection{Kind: PlaceDereference, Token: place.RootToken})
		place.Type = *place.Type.Element
		place.RootKind = PlaceRootDeref
	}
	return localOriginWithPlaces(localReferenceOrigin{Name: place.Root, Token: place.RootToken, Mutable: mutable}, []Place{place})
}

// referenceContentsForBinding reads existing aggregate contents through value
// and reference arguments/receivers. A single known stored subobject can be
// rebased; unknown or multi-origin containers remain without a content proof.
// Rules: rules/memory/borrowing.md — §§12–14; rules/memory/lifetime_analysis.md — §28;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§66–69.
func (a *Analyzer) referenceContentsForBinding(expr ast.Expression) map[string]localReferenceOrigin {
	if ref, ok := expr.(*ast.RefExpression); ok {
		return a.referenceContentsForBinding(ref.Value)
	}
	if prefix, ok := expr.(*ast.PrefixExpression); ok && prefix.Operator == "<-" {
		return a.referenceContentsForBinding(prefix.Right)
	}
	if contents := a.containedReferenceOrigins(expr); len(contents) > 0 {
		return contents
	}
	place, ok := a.referencePlaceOrigin(expr)
	if !ok || place.AmbiguousProvenance || len(place.AlternativeOrigins) > 0 {
		return nil
	}
	container, ok := a.localRefContainers[place.Root]
	if !ok || container.Unknown || len(container.Contained) == 0 {
		return nil
	}
	path := ""
	for _, p := range place.Projections {
		switch p.Kind {
		case PlaceField:
			path += "." + p.Name
		case PlaceIndex:
			if p.DynamicIndex {
				return nil
			}
			path += "[" + placeConstantIndexValue(p.ConstantIndex).String() + "]"
		case PlaceDereference:
		default:
			return nil
		}
	}
	result := map[string]localReferenceOrigin{}
	for key, child := range container.Contained {
		if strings.HasPrefix(key, path) {
			suffix := strings.TrimPrefix(key, path)
			if strings.HasPrefix(suffix, ".") || strings.HasPrefix(suffix, "[") {
				result[suffix] = cloneLocalReferenceOrigin(child)
			}
		}
	}
	return result
}

// containedReferenceOrigins preserves each stored reference dependency through
// aggregate construction and value wrappers. Selected union constructors use
// recorded origins, never a call/struct-literal spelling distinction.
// Rules: rules/memory/lifetime_analysis.md §§14,28;
// rules/memory/borrowing.md §§12–14; rules/declarations/unions.md §5.
func (a *Analyzer) containedReferenceOrigins(expr ast.Expression) map[string]localReferenceOrigin {
	out := map[string]localReferenceOrigin{}
	if _, constructor := a.resolvedUnionConstructions[expr]; constructor {
		if origin, known := a.expressionReferenceOrigins[expr]; known {
			prefixContainedOrigins("", origin.Contained, out)
		}
		return out
	}
	if operand, converted := a.borrowKeepingConversion(expr); converted {
		return a.containedReferenceOrigins(operand)
	}
	switch expr := expr.(type) {
	case *ast.PrefixExpression:
		if expr.Operator == "<-" {
			return a.containedReferenceOrigins(expr.Right)
		}
	case *ast.Identifier:
		if origin, ok := a.localRefContainers[expr.Value]; ok {
			prefixContainedOrigins("", origin.Contained, out)
		} else if root, bound := a.rootPlace(expr.Value); bound && root.RootKind == PlaceRootParameter && holdsNamedParts(root.Type) {
			a.parameterFieldOrigins(root, "", out)
		} else if bound && root.RootKind == PlaceRootParameter && hidesBorrow(root.Type) {
			out["."+hiddenField(root.Type)] = environmentOrigin(root)
		}
	case *ast.LambdaExpression:
		return a.lambdaContainedOrigins(expr)
	case *ast.CallExpression, *ast.NewExpression, *ast.TryExpression, *ast.MatchExpression:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok {
			prefixContainedOrigins("", origin.Contained, out)
		}
	case *ast.MemberExpression, *ast.IndexExpression:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok {
			prefixContainedOrigins("", origin.Contained, out)
			return out
		}
		return a.partReferenceOrigins(expr)
	case *ast.StructLiteral:
		for _, field := range expr.Fields {
			if field == nil || field.Value == nil {
				continue
			}
			if field.Spread {
				prefixContainedOrigins("", a.containedReferenceOrigins(field.Value), out)
				continue
			}
			path := "." + field.Name.Value
			if origin, ok := a.directReferenceOrigin(field.Value); ok {
				out[path] = origin
			} else if a.carriesNoReference(field.Value) {
				out[path] = localReferenceOrigin{Empty: true}
			}
			prefixContainedOrigins(path, a.containedReferenceOrigins(field.Value), out)
		}
	case *ast.ArrayLiteral:
		for index, element := range expr.Elements {
			if spread, ok := element.(*ast.SpreadExpression); ok {
				for childPath, child := range a.containedReferenceOrigins(spread.Value) {
					if close := strings.IndexByte(childPath, ']'); strings.HasPrefix(childPath, "[") && close >= 0 {
						out["[*]"+childPath[close+1:]] = cloneLocalReferenceOrigin(child)
					}
				}
				continue
			}
			if _, isRange := element.(*ast.RangeExpression); isRange {
				// A range segment has constant bounds and carries no reference.
				continue
			}
			path := "[" + strconv.Itoa(index) + "]"
			if origin, ok := a.directReferenceOrigin(element); ok {
				out[path] = origin
			}
			prefixContainedOrigins(path, a.containedReferenceOrigins(element), out)
		}
	case *ast.SpreadExpression:
		return a.containedReferenceOrigins(expr.Value)
	case *ast.BitExtractionExpression:
		return a.containedReferenceOrigins(expr.Value)
	case *ast.ConversionExpression:
		return a.containedReferenceOrigins(expr.Value)
	case *ast.OkExpression:
		a.channelReferenceOrigins(".Ok", expr.Value, out)
	case *ast.ErrExpression:
		a.channelReferenceOrigins(".Err", expr.Value, out)
	}
	return out
}

// channelReferenceOrigins keeps the origins of a Result payload apart by the
// channel that carries it, as a constructed variant does.
// Rules: rules/memory/lifetime_analysis.md §§11.2,14.7(2).
func (a *Analyzer) channelReferenceOrigins(channel string, value ast.Expression, out map[string]localReferenceOrigin) {
	if value == nil {
		return
	}
	if origin, ok := a.directReferenceOrigin(value); ok {
		out[channel] = origin
	}
	prefixContainedOrigins(channel, a.containedReferenceOrigins(value), out)
}

// callerOwnedRoot reports a Place in a formal parameter or in the receiver of
// a method: the caller knows what it holds. An init builds its own instance.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/declarations/impl.md — §§ 8, 15.
func (a *Analyzer) callerOwnedRoot(place Place) bool {
	return place.RootKind == PlaceRootParameter ||
		place.Root == "self" && a.currentFunctionMetadata.ImplTarget != "" && !a.currentFunctionMetadata.Initializer && !a.currentFunctionMetadata.Static
}

// partReferenceOrigins selects what a field or an element of an aggregate
// contains, below the path of expr.
// Rules: rules/memory/borrowing.md §§12–14; rules/memory/lifetime_analysis.md §§14,28.
func (a *Analyzer) partReferenceOrigins(expr ast.Expression) map[string]localReferenceOrigin {
	out := map[string]localReferenceOrigin{}
	if typ, known := a.expressionTypes[expr]; known && (typeCarriesReferenceOrigin(typ) || !mayHoldBorrow(typ)) {
		return out
	}
	root, path, ok := a.aggregateAccessPath(expr)
	if !ok {
		if part, known := a.producedPartOrigin(expr); known {
			prefixContainedOrigins("", part.Contained, out)
		}
		return out
	}
	container, tracked := a.localRefContainers[root]
	if !tracked {
		if place, resolved := a.resolvePlace(expr); resolved && a.callerOwnedRoot(place) && holdsNamedParts(place.Type) {
			a.parameterFieldOrigins(place, "", out)
		} else if resolved && a.callerOwnedRoot(place) && hidesBorrow(place.Type) {
			out["."+hiddenField(place.Type)] = environmentOrigin(place)
		}
		return out
	}
	if part, known := selectContents(container.Contained, path); known {
		prefixContainedOrigins("", part.Contained, out)
	}
	return out
}

// arenaOriginAlternatives keeps the origins of a reference type that lie in
// Arena storage, with their domains and epochs.
// Rules: rules/memory/arena.md — §§ 38, 44.
func arenaOriginAlternatives(typ Type) []ReferenceOriginAlternative {
	var origins []ReferenceOriginAlternative
	for _, origin := range referenceOriginAlternatives(typ) {
		if origin.Storage == StorageOriginArena && origin.Name != "" {
			origins = append(origins, origin)
		}
	}
	return origins
}

// checkStaleHeldReference rejects reading a reference stored in a field or
// element after the Reset or Release that ended the epoch it was stored in.
// Rules: rules/memory/arena.md — §§ 38(1–4), 44(1); rules/memory/reference_model.md — § 30(2–6).
func (a *Analyzer) checkStaleHeldReference(expr ast.Expression, token lexer.Token) bool {
	held, ok := a.containedOriginForAccess(expr)
	if !ok {
		return false
	}
	for _, origin := range held.Arena {
		if a.arenaGenerationCurrent(origin.Name, origin.Generation) {
			continue
		}
		display := origin.DisplayName
		if display == "" {
			display = origin.Name
		}
		a.reportArenaUseAfterInvalidation(Symbol{Name: expr.String()}, origin.Name, display, origin.Token, origin.Generation, token)
		return true
	}
	return false
}
