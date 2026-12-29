package sema

import (
	"fmt"
	"math/big"
	"strings"

	"sec/internal/ast"
)

// ResolvedDynamicArrayPlan is the read-only Sema fact of one owning dynamic
// array `T[]` (P18-05). Its type-level part holds for every value of the
// type: `T[]` is MoveOnly and non-trivially destructible for every T, and its
// canonical empty default is an initialized owner with length and capacity
// zero, no backing storage and no constructed element, which allocates
// nothing. Owner is set when the value is a Place: the storage of the owning
// descriptor and the separate invalidation domain of its backing store.
//
// Capacity, allocation context, backing relation and reclamation authority
// belong to the producing operation's allocation plan (P18-06/07), not to the
// type: the empty owner has no backing at all.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 5, 7–11, 24, 54–55
//   - rules/collections/collections.md — §§ 6.1–6.3, 12.2
//   - rules/types/default_values.md — "Owning dynamic arrays"
//   - rules/memory/storage.md — §§ 3.6, 3.9(2), 22
type ResolvedDynamicArrayPlan struct {
	ArrayType        Type
	ElementType      Type
	CopyClass        CopyClassification
	ElementCopyClass CopyClassification
	// EmptyDefault: the canonical default exists independently of T's
	// defaultability and constructs no element.
	EmptyDefault bool
	// DefaultAllocates is always false: implicit default initialization
	// never dynamically allocates, so a no-allocation profile still has the
	// empty owner (package18 §§ 6, 18).
	DefaultAllocates bool
	// MutableDefaultDeclaration: `let mut v: T[]` initializes the empty
	// owner; an immutable declaration still requires an initializer.
	MutableDefaultDeclaration    bool
	ImmutableRequiresInitializer bool
	// RequiresDestruction is always true: another value of the type may own
	// backing storage. Destroying the empty owner is a no-op specialization.
	RequiresDestruction        bool
	ElementRequiresDestruction bool
	DestructionPlan            DestructionPlanID
	// ElementDestructionPlan is empty when T is trivially destructible.
	ElementDestructionPlan DestructionPlanID
	// EmptyBackingRelation and EmptyReclamation describe the canonical empty
	// owner: no backing and no reclamation until backing is established
	// (package18 § 22).
	EmptyBackingRelation BackingRelation
	EmptyReclamation     ReclamationAuthority
	// BackingAddressStability is the normal class of established backing;
	// the descriptor itself may move independently (§ 70).
	BackingAddressStability AddressStability
	// DestructionTransitions is the ordered backing work of destroying an
	// owner with live backing: destroy elements in reverse index order when
	// T needs destruction, end the backing domain, then reclaim the bytes
	// only under the backing's OwningValue authority (§§ 13, 30). The empty
	// owner skips it (§ 9).
	DestructionTransitions []BackingTransitionKind
	Owner                  *DynamicArrayOwner
}

// DynamicArrayOwner identifies a dynamic-array value held in a Place. The
// collection object (the owning descriptor in OwnerStorage) is distinct from
// its backing domain: element references and slices depend on the backing
// incarnation, not on the descriptor's storage (package18 § 24). A zero
// BackingDomain is unknown, for an owner reached through a runtime index or
// storage Sema cannot identify.
type DynamicArrayOwner struct {
	Place         Place
	OwnerStorage  StorageIdentityID
	OwnerOrigin   StorageOrigin
	BackingDomain InvalidationDomainID
	// AccessDomain is the domain an element Place or borrow depends on: the
	// owner's own backing; for an owner reached through a runtime index, the
	// backing of the nearest enclosing owner; otherwise a domain naming the
	// path that reaches it within the function.
	AccessDomain InvalidationDomainID
	// Reached: the owner lies below a reference value no binding names, such
	// as a call returning a reference.
	Reached bool
	// Temporary: the owner is a fresh value no binding holds; Place is the
	// compiler-materialized one it is observed through.
	Temporary bool
}

// growableElement returns the element type of an owning sequence with growable
// contiguous backing: `T[]` or the dynamic `list[T]`. Both store Len live
// elements in one relocatable backing; list[T, Capacity] has bounded storage.
// Rules: rules/collections/collections.md — §§ 3, 13.1–13.3.
func growableElement(typ Type) (Type, bool) {
	if typ.Kind == ArrayType && arrayShapeOf(typ) == ArrayShapeDynamic && typ.Element != nil {
		return *typ.Element, true
	}
	if isCompilerKnownListType(typ) && dynamicCollection(typ) {
		return typ.TypeArgs[0], true
	}
	return Type{}, false
}

// ownsGrowableBacking reports a type growableElement recognizes.
// Rules: rules/collections/collections.md — §§ 3, 13.1–13.3.
func ownsGrowableBacking(typ Type) bool {
	_, growable := growableElement(typ)
	return growable
}

// ResolveDynamicArrayPlan derives the type-level plan of an owning dynamic
// array or dynamic list. It is pure and reports false for any other type.
// Rules: rules/collections/collections.md — §§ 3, 13.1–13.3.
func ResolveDynamicArrayPlan(typ Type) (ResolvedDynamicArrayPlan, bool) {
	element, growable := growableElement(typ)
	if !growable {
		return ResolvedDynamicArrayPlan{}, false
	}
	plan := ResolvedDynamicArrayPlan{
		ArrayType: typ, ElementType: element,
		CopyClass: CopyClassificationOf(typ), ElementCopyClass: CopyClassificationOf(element),
		EmptyDefault: true, MutableDefaultDeclaration: true, ImmutableRequiresInitializer: true,
		RequiresDestruction:        !TriviallyDestructible(typ),
		ElementRequiresDestruction: !TriviallyDestructible(element),
		DestructionPlan:            destructionPlanIDOf(typ),
	}
	if plan.ElementRequiresDestruction {
		plan.ElementDestructionPlan = destructionPlanIDOf(element)
		plan.DestructionTransitions = append(plan.DestructionTransitions, BackingTransitionDestroyElements)
	}
	plan.EmptyBackingRelation, plan.EmptyReclamation = BackingRelationNone, ReclamationNone
	plan.BackingAddressStability = AddressStabilityMovable
	plan.DestructionTransitions = append(plan.DestructionTransitions, BackingTransitionEndDomain, BackingTransitionReclaimPerPlan)
	return plan, true
}

// recordDynamicArrayOwner allocates the backing-domain identity of a
// dynamic-array owner Place when Sema publishes the Place, so the query
// never allocates (P17-14 discipline).
func (a *Analyzer) recordDynamicArrayOwner(expr ast.Expression, place Place) {
	if _, dynamic := ResolveDynamicArrayPlan(place.Type); !dynamic {
		return
	}
	owner := DynamicArrayOwner{Place: clonePlace(place), OwnerStorage: place.StorageIdentity, OwnerOrigin: place.StorageOrigin}
	if key, known := dynamicArrayBackingKey(place); known {
		owner.BackingDomain = a.placeIdentities.invalidationDomain(key)
	}
	owner.AccessDomain = owner.BackingDomain
	if owner.AccessDomain == 0 {
		owner.AccessDomain = a.dynamicArrayBackingDomainOf(place)
	}
	if owner.AccessDomain == 0 {
		if key, named := dynamicArrayAccessKey(place); named {
			owner.AccessDomain = a.placeIdentities.invalidationDomain(key)
		}
	}
	if a.dynamicArrayOwners == nil {
		a.dynamicArrayOwners = map[ast.Expression]DynamicArrayOwner{}
	}
	a.dynamicArrayOwners[expr] = owner
}

// recordTemporaryArrayOwner publishes the owner of a fresh `T[]` value that an
// expression only observes (`Make().Len`, `x in Make()`, `for x in Make()`):
// a compiler-materialized Place with its own storage and backing identity,
// owned until its full expression or loop ends.
// Rules: rules/memory/borrowing.md — § 5.4; rules/memory/destruction.md — § 8(7);
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 40–41, 49.
func (a *Analyzer) recordTemporaryArrayOwner(expr ast.Expression) {
	if a.summaryPass || expr == nil {
		return
	}
	typ, ok := a.expressionTypes[expr]
	if _, dynamic := ResolveDynamicArrayPlan(typ); !ok || !dynamic {
		return
	}
	place, fresh := a.temporaryPathPlace(expr)
	if !fresh {
		a.recordReachedArrayOwner(expr)
		return
	}
	a.recordDynamicArrayOwner(expr, place)
	owner := a.dynamicArrayOwners[expr]
	owner.Temporary = true
	a.dynamicArrayOwners[expr] = owner
}

// recordReachedArrayOwner publishes the owner of a `T[]` stored below a
// reference value that no binding names (`Pick(ref box).items`): the call names
// the path, and the referent's storage stays unknown.
// Rules: rules/memory/reference_model.md — reference-mediated Place access;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 24, 40-41.
func (a *Analyzer) recordReachedArrayOwner(expr ast.Expression) {
	if _, held := a.dynamicArrayOwners[expr]; held {
		return
	}
	var projections []PlaceProjection
	root := expr
	for {
		switch step := root.(type) {
		case *ast.MemberExpression:
			if step.Property == nil || a.propertyReadValue(step) {
				return
			}
			projections = append([]PlaceProjection{{Kind: PlaceField, Name: step.Property.Value, Token: step.Property.Token}}, projections...)
			root = step.Object
			continue
		case *ast.IndexExpression:
			index := PlaceProjection{Kind: PlaceIndex, DynamicIndex: true, Token: step.Token}
			if constant, known := a.integerConstantValue(step.Index); known {
				index.DynamicIndex, index.ConstantIndex = false, new(big.Int).Set(constant)
			}
			projections = append([]PlaceProjection{index}, projections...)
			root = step.Left
			continue
		}
		break
	}
	call, ok := root.(*ast.CallExpression)
	if typ := a.expressionTypes[root]; !ok || typ.Kind != ReferenceType || len(projections) == 0 {
		return
	}
	token := expressionToken(call)
	a.recordDynamicArrayOwner(expr, Place{
		Root: call.String(), RootToken: token, RootID: a.placeRootID(token), RootKind: PlaceRootDeref,
		Projections: projections, Type: a.expressionTypes[expr],
	})
	if owner, recorded := a.dynamicArrayOwners[expr]; recorded {
		owner.Reached = true
		a.dynamicArrayOwners[expr] = owner
	}
}

// temporaryPathPlace is the Place of a fresh owned value, or of a stored field
// path below one (`Make().items`): the fresh aggregate is the temporary.
// Rules: rules/memory/borrowing.md — § 5.4; rules/memory/destruction.md — § 8(7).
func (a *Analyzer) temporaryPathPlace(expr ast.Expression) (Place, bool) {
	root, steps := expr, []*ast.MemberExpression(nil)
	for !a.propertyReadValue(root) {
		member, ok := root.(*ast.MemberExpression)
		if !ok {
			break
		}
		root, steps = member.Object, append([]*ast.MemberExpression{member}, steps...)
	}
	if _, try := root.(*ast.TryExpression); !try && !a.propertyReadValue(root) && !a.freshTemporaryBorrowSource(root) {
		return Place{}, false
	}
	place := a.temporaryPlace(root, a.expressionTypes[root], false)
	for _, step := range steps {
		if place.Type.Kind != StructType {
			return Place{}, false
		}
		field, ok := lookupStructField(place.Type, step.Property.Value)
		if !ok {
			return Place{}, false
		}
		place = appendPlaceProjection(place, PlaceProjection{Kind: PlaceField, Name: step.Property.Value, Token: step.Property.Token})
		place.Type = field
	}
	return place, true
}

// recordTemporaryFieldPlace publishes the Place of a nested stored field read
// below a fresh owned aggregate (`Make().inner.id`), whose intermediate field
// is observed in place and never copied out.
// Rules: rules/memory/destruction.md — § 8(7).
func (a *Analyzer) recordTemporaryFieldPlace(expr *ast.MemberExpression) {
	a.recordTemporaryElementRoot(expr)
	if _, nested := expr.Object.(*ast.MemberExpression); a.summaryPass || !nested {
		return
	}
	place, fresh := a.temporaryPathPlace(expr)
	if !fresh || len(place.Projections) < 2 {
		return
	}
	if a.temporaryFieldPlaces == nil {
		a.temporaryFieldPlaces = map[*ast.MemberExpression]Place{}
	}
	a.temporaryFieldPlaces[expr] = place
}

// TemporaryFieldPlaceOf returns the Place of a nested stored field read below a
// fresh owned aggregate.
// Rules: rules/memory/destruction.md — § 8(7).
func (a *Analyzer) TemporaryFieldPlaceOf(expr *ast.MemberExpression) (Place, bool) {
	if a == nil {
		return Place{}, false
	}
	place, ok := a.temporaryFieldPlaces[expr]
	return clonePlace(place), ok
}

// recordTemporaryElementRoot publishes the Place of a fresh owned value when a
// field below one of its array elements is read (`Make()[i].id`,
// `Make().items[i].id`): the element is observed in place, and the whole value
// stays owned to the end of its full expression.
// Rules: rules/memory/destruction.md — § 8(7); rules/memory/borrowing.md — § 5.4.
func (a *Analyzer) recordTemporaryElementRoot(expr *ast.MemberExpression) {
	if a.summaryPass || a.propertyReadValue(expr) {
		return
	}
	root, indexed := expr.Object, false
	for !a.propertyReadValue(root) {
		if index, ok := root.(*ast.IndexExpression); ok {
			root, indexed = index.Left, true
			continue
		}
		member, ok := root.(*ast.MemberExpression)
		if !ok {
			break
		}
		root = member.Object
	}
	if typ, typed := a.expressionTypes[root]; !indexed || !typed || typ.Kind == ReferenceType || TriviallyDestructible(typ) {
		return
	}
	place, fresh := a.temporaryPathPlace(root)
	if !fresh {
		return
	}
	if a.temporaryElementRoots == nil {
		a.temporaryElementRoots = map[ast.Expression]Place{}
	}
	a.temporaryElementRoots[root] = place
}

// TemporaryElementRootOf returns the Place of a fresh owned value of which the
// program reads a field below an array element.
// Rules: rules/memory/destruction.md — § 8(7).
func (a *Analyzer) TemporaryElementRootOf(expr ast.Expression) (Place, bool) {
	if a == nil {
		return Place{}, false
	}
	place, ok := a.temporaryElementRoots[expr]
	return clonePlace(place), ok
}

// dynamicArrayBackingKey names the backing store of the owner at one exact
// statically identified Place: its root storage plus the field and constant
// index path. An owner reached through a reference whose referent storage is
// the caller's (`fn F(b: ref Box)`, `b.Items`) is named by the binding that
// reaches it instead: that names the backing within this function without
// claiming the holder's storage or the referent's identity. A borrow already
// excludes a change through any other path. A runtime index has no static
// backing identity.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 24, 40-45, 77;
// rules/memory/borrowing.md — § 5.
func dynamicArrayBackingKey(place Place) (string, bool) {
	root := fmt.Sprintf("%d", place.StorageIdentity)
	if place.StorageIdentity == 0 {
		if place.RootID == 0 || place.AmbiguousProvenance || len(place.AlternativeOrigins) != 0 {
			return "", false
		}
		root = fmt.Sprintf("referent-of-%d", place.RootID)
	}
	var path strings.Builder
	for step, projection := range place.Projections {
		switch {
		case projection.Kind == PlaceDereference && step == 0 && place.StorageIdentity == 0:
			// The root already names the referent of its binding.
		case projection.Kind == PlaceField || projection.Kind == PlaceUnionPayload:
			path.WriteString("." + projection.Name)
		case projection.Kind == PlaceIndex && projection.ConstantIndex != nil:
			path.WriteString("[" + projection.ConstantIndex.String() + "]")
		default:
			return "", false
		}
	}
	return "dynamic-array-backing:" + root + path.String(), true
}

// dynamicArrayAccessKey names the path to an owner whose backing has no static
// identity and no enclosing owner, such as `items` of an element of a borrowed
// slice: the root binding and every step, a runtime index by its evaluation.
// It is a dependency within one function, never a claim about the storage.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 24, 77.
func dynamicArrayAccessKey(place Place) (string, bool) {
	if place.RootID == 0 {
		return "", false
	}
	var path strings.Builder
	for _, projection := range place.Projections {
		fmt.Fprintf(&path, "/%s:%s", projection.Kind, projection.Name)
		if projection.ConstantIndex != nil {
			path.WriteString(projection.ConstantIndex.String())
		} else if projection.DynamicIndex {
			fmt.Fprintf(&path, "?%d", projection.DynamicIndexID)
		}
	}
	return fmt.Sprintf("dynamic-array-access:%d%s", place.RootID, path.String()), true
}

// ResolvedDynamicArrayPlanOf reads the plan of an expression of type `T[]` or
// `list[T]`, or a reference to a list, with its owner identities when the expression is a published Place. It
// allocates nothing and infers nothing; the result is detached.
func (a *Analyzer) ResolvedDynamicArrayPlanOf(expr ast.Expression) (ResolvedDynamicArrayPlan, bool) {
	if a == nil || expr == nil {
		return ResolvedDynamicArrayPlan{}, false
	}
	typ, ok := a.ResolvedTypeOf(expr)
	if !ok {
		return ResolvedDynamicArrayPlan{}, false
	}
	plan, dynamic := ResolveDynamicArrayPlan(dereferenceType(typ))
	if !dynamic {
		return ResolvedDynamicArrayPlan{}, false
	}
	if owner, held := a.dynamicArrayOwners[expr]; held {
		owner.Place = clonePlace(owner.Place)
		plan.Owner = &owner
	}
	plan.DestructionTransitions = append([]BackingTransitionKind(nil), plan.DestructionTransitions...)
	return plan, true
}

// IsDynamicArrayLengthCall reports whether a call is the compiler-known
// len(...) of an owning dynamic array: the same uint count as `.Len`
// (MD-074; package18 §§ 13, 50).
func (a *Analyzer) IsDynamicArrayLengthCall(call *ast.CallExpression) bool {
	return a != nil && a.dynamicArrayLengthCalls[call]
}

// IsFixedArrayLengthCall reports whether a call is the compiler-known len(...)
// of a fixed array or a reference to one: the same uint count as `.Len`.
// Rules: rules/compiler/compiler_known_members.md — §§ 41(2A), 41(7).
func (a *Analyzer) IsFixedArrayLengthCall(call *ast.CallExpression) bool {
	return a != nil && a.fixedArrayLengthCalls[call]
}

// IsStringSubrangeCall reports whether a call is the validated core-private
// __StringSliceUnchecked(value, start, end).
// Rules: rules/compiler/compiler_known_members.md — "Internal core string-slice helper".
func (a *Analyzer) IsStringSubrangeCall(call *ast.CallExpression) bool {
	return a != nil && a.stringSubrangeCalls[call]
}

// IsStringLengthCall reports whether a call is the compiler-known len(...)
// of a builtin string value: the same Unicode scalar count as `.Len`.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 5.
func (a *Analyzer) IsStringLengthCall(call *ast.CallExpression) bool {
	return a != nil && a.stringLengthCalls[call]
}
