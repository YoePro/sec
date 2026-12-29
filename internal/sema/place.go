package sema

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

type PlaceProjectionKind string

const (
	PlaceField        PlaceProjectionKind = "field"
	PlaceProperty     PlaceProjectionKind = "property"
	PlaceIndex        PlaceProjectionKind = "index"
	PlaceSlice        PlaceProjectionKind = "slice"
	PlaceDereference  PlaceProjectionKind = "dereference"
	PlaceUnionPayload PlaceProjectionKind = "union-payload"
)

type PlaceProjection struct {
	Kind PlaceProjectionKind
	Name string
	// Overlapping marks a member of a C union: every other member of the same
	// union is the same storage (rules/platform/ffi.md § 18).
	Overlapping   bool `json:",omitempty"`
	ConstantIndex *big.Int
	DynamicIndex  bool
	// DynamicIndexID identifies the evaluated runtime index expression of a
	// dynamic index (package15.md § 14); IndexType, IndexSigned, ArrayLength
	// and IndexProof retain the P14 index facts when known.
	DynamicIndexID DynamicIndexID
	IndexType      Type
	IndexSigned    bool
	ArrayLength    *big.Int
	IndexProof     ArrayIndexProofKind
	// SliceStart and SliceEnd are the exact normalized half-open bounds of a
	// slice projection; nil marks an endpoint that is not a compile-time
	// constant. They are arbitrary precision so no correctness decision
	// depends on host int64 width (package16.md §§ 25, 27-29).
	SliceStart *big.Int
	SliceEnd   *big.Int
	// SliceEndOpen retains an omitted end relative to the source extent, even
	// when that extent is unknown in a function summary (P16 §§15,66–67).
	SliceEndOpen bool `json:"-"`
	// DynamicRange is a compiler-only evaluated-range identity (P16 §§ 26–28).
	// It is not portable separate-compilation metadata or a runtime tag.
	DynamicRange SliceRangeID `json:"-"`
	// symbolic relates a runtime index or range to immutable bindings, so two
	// of them can be proven disjoint (rules/memory/borrowing.md §§ 14.2, 14.3).
	symbolic *symbolicBounds
	// touched names the stored fields a property's accessors can reach; nil is
	// unknown (rules/memory/borrowing.md § 13.3(2)).
	touched *receiverFootprint
	Token   lexer.Token
}

// clonePlaceConstantIndex creates an independently owned exact integer so
// copying Place facts never exposes analyzer-owned mutable big.Int storage.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §13 "Constant index representation"
//   - rules/mlir/semantic-ir/sec_semantic_ir_place_reference_v1.md — §4 "Constant index precision"
func clonePlaceConstantIndex(index *big.Int) *big.Int {
	if index == nil {
		return nil
	}
	return new(big.Int).Set(index)
}

// clonePlaceProjection defensively copies arbitrary-precision projection data.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §13 "Constant index representation"
func clonePlaceProjection(projection PlaceProjection) PlaceProjection {
	projection.ConstantIndex = clonePlaceConstantIndex(projection.ConstantIndex)
	projection.ArrayLength = clonePlaceConstantIndex(projection.ArrayLength)
	projection.SliceStart = clonePlaceConstantIndex(projection.SliceStart)
	projection.SliceEnd = clonePlaceConstantIndex(projection.SliceEnd)
	return projection
}

// CanonicalProjectionKind is the normalized P15 projection category: field,
// constant-index, dynamic-index, union-payload and dereference are canonical;
// slice and property are retained only as deferred compatibility data and a
// property never forms an addressable field Place.
type CanonicalProjectionKind string

const (
	CanonicalProjectionField        CanonicalProjectionKind = "field"
	CanonicalProjectionConstant     CanonicalProjectionKind = "constant-index"
	CanonicalProjectionDynamic      CanonicalProjectionKind = "dynamic-index"
	CanonicalProjectionUnionPayload CanonicalProjectionKind = "union-payload"
	CanonicalProjectionDereference  CanonicalProjectionKind = "dereference"
	CanonicalProjectionSlice        CanonicalProjectionKind = "deferred-slice"
	CanonicalProjectionProperty     CanonicalProjectionKind = "deferred-property"
)

// Canonical normalizes one projection (P15-14).
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — § 12 "Place projections"
//   - rules/compiler/semantic_ir.md — § 10(8)
func (projection PlaceProjection) Canonical() CanonicalProjectionKind {
	switch projection.Kind {
	case PlaceField:
		return CanonicalProjectionField
	case PlaceIndex:
		if projection.DynamicIndex {
			return CanonicalProjectionDynamic
		}
		return CanonicalProjectionConstant
	case PlaceUnionPayload:
		return CanonicalProjectionUnionPayload
	case PlaceDereference:
		return CanonicalProjectionDereference
	case PlaceSlice:
		return CanonicalProjectionSlice
	default:
		return CanonicalProjectionProperty
	}
}

// clonePlaceProjections returns independent immutable-by-convention Place
// projection facts, including each exact constant index.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §13 "Constant index representation"
func clonePlaceProjections(projections []PlaceProjection) []PlaceProjection {
	cloned := make([]PlaceProjection, len(projections))
	for index, projection := range projections {
		cloned[index] = clonePlaceProjection(projection)
	}
	return cloned
}

// placeConstantIndexValue preserves the legacy zero value of PlaceProjection
// as exact integer zero while all analyzed constant projections carry a
// non-nil arbitrary-precision value.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §13 "Constant index representation"
func placeConstantIndexValue(index *big.Int) *big.Int {
	if index == nil {
		return new(big.Int)
	}
	return index
}

// placeConstantIndexesEqual compares semantic integer values rather than
// pointer identity and therefore remains exact beyond host integer widths.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §13 "Constant index representation"
//   - rules/mlir/semantic-ir/sec_semantic_ir_place_reference_v1.md — §5 "Place relationships"
func placeConstantIndexesEqual(left, right *big.Int) bool {
	return placeConstantIndexValue(left).Cmp(placeConstantIndexValue(right)) == 0
}

// PlaceRootID is the compiler-owned identity of a Place root binding. Zero
// means no identity was assigned, and comparisons then fall back to the root
// display name. It is never a numeric address or a source name.
type PlaceRootID uint32

// PlaceRootKind classifies the binding role of a Place root.
type PlaceRootKind string

const (
	PlaceRootLocal     PlaceRootKind = "local"
	PlaceRootParameter PlaceRootKind = "parameter"
	PlaceRootReceiver  PlaceRootKind = "receiver"
	PlaceRootStatic    PlaceRootKind = "static"
	PlaceRootDeref     PlaceRootKind = "deref"
)

// Place identifies a reusable semantic storage path. It is frontend-only
// analysis data and introduces no runtime representation or borrow counter.
type Place struct {
	// Root is the display name of the root binding; RootID is its identity.
	Root      string
	RootID    PlaceRootID
	RootKind  PlaceRootKind
	RootToken lexer.Token
	// StorageIdentity is the storage-domain identity of the root
	// (storage.md § 3.6), StorageOrigin its canonical origin, and
	// AddressSpace its storage.md § 16 memory space. Zero values are unknown.
	StorageIdentity StorageIdentityID
	StorageOrigin   StorageOrigin
	AddressSpace    AddressSpaceID
	Projections     []PlaceProjection
	Type            Type
	Mutable         bool
	Addressable     bool
	// AmbiguousProvenance is set when loop control flow joins different
	// referent Places for the same reference binding. Direct access remains
	// protected by the joined owner borrows, but creating another reference
	// requires one canonical origin and is rejected.
	AmbiguousProvenance bool
	// AlternativeOrigins contains additional compile-time referent Places when
	// control flow joins a finite set of known reference origins. The primary
	// Place remains in Root/Projections; no runtime provenance tag is emitted.
	AlternativeOrigins []Place
	// ReferenceHolder names the reference/slice binding through which this
	// canonical place was reached. Its own borrow grants access to the referent
	// and must therefore not conflict with accesses performed through it.
	ReferenceHolder string
	// PartialMoveSafe is deliberately narrower than addressability. It is true
	// only for independently tracked local struct storage, never for aliases,
	// properties, registers, indexes, slices, or other externally observable
	// storage.
	PartialMoveSafe bool
	// CustomFreeOwner names the outermost type with custom free whose field
	// this Place projects through, and CustomFreeOwnerPlace the Place of that
	// complete value. Ownership may not be transferred out of such a field.
	CustomFreeOwner      string
	CustomFreeOwnerPlace string
}

// String derives diagnostic presentation from the exact canonical Place path;
// it never narrows a constant index to a host-sized integer.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §9 "Current place implementation debt" and §13 "Constant index representation"
func (p Place) String() string {
	var out strings.Builder
	out.WriteString(p.Root)
	for _, projection := range p.Projections {
		switch projection.Kind {
		case PlaceField, PlaceProperty:
			out.WriteByte('.')
			out.WriteString(projection.Name)
		case PlaceIndex:
			if projection.DynamicIndex {
				out.WriteString("[*]")
			} else {
				out.WriteByte('[')
				out.WriteString(placeConstantIndexValue(projection.ConstantIndex).String())
				out.WriteByte(']')
			}
		case PlaceSlice:
			out.WriteByte('[')
			if projection.SliceStart == nil {
				out.WriteByte('*')
			} else if projection.SliceStart.Sign() != 0 {
				out.WriteString(projection.SliceStart.String())
			}
			if projection.SliceEnd != nil {
				out.WriteString("..<")
				out.WriteString(projection.SliceEnd.String())
			} else {
				out.WriteString("..")
			}
			out.WriteByte(']')
		case PlaceDereference:
			out.WriteString(".*")
		case PlaceUnionPayload:
			out.WriteString(".<")
			out.WriteString(projection.Name)
			out.WriteByte('>')
		}
	}
	return out.String()
}

// PlaceRelationship is the canonical structural relationship between two
// Places. Borrowing, moves, destruction, iteration invalidation and future
// data-race analysis consume this one classification.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §15 "Place relationship"
//   - rules/mlir/semantic-ir/sec_semantic_ir_place_reference_v1.md — §5 "Place relationships"
type PlaceRelationship string

const (
	PlaceSame                   PlaceRelationship = "same"
	PlaceDisjoint               PlaceRelationship = "disjoint"
	PlaceContains               PlaceRelationship = "contains"
	PlaceContainedBy            PlaceRelationship = "contained-by"
	PlacePotentiallyOverlapping PlaceRelationship = "potentially-overlapping"
	PlaceUnknown                PlaceRelationship = "unknown"
)

// MayOverlap reports whether the relationship admits shared storage. Unknown
// is conservative and therefore may overlap.
func (r PlaceRelationship) MayOverlap() bool {
	return r != PlaceDisjoint
}

// EnclosesOrMayEnclose reports whether the left Place is, contains, or may
// be or contain the right Place.
func (r PlaceRelationship) EnclosesOrMayEnclose() bool {
	return r == PlaceSame || r == PlaceContains || r == PlacePotentiallyOverlapping || r == PlaceUnknown
}

// Relationship classifies left relative to right. A finite set of
// alternative origins is compared pairwise and joined; a Place without a
// resolved root or with ambiguous provenance degrades to Unknown.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §15 "Place relationship", §17 "Field disjointness", §18 "Array element disjointness", §19 "Union variant place relationship", §20 "Alternative origins"
//   - rules/mlir/semantic-ir/sec_semantic_ir_place_reference_v1.md — §5 "Place relationships"
func Relationship(left, right Place) PlaceRelationship {
	if left.AmbiguousProvenance || right.AmbiguousProvenance {
		return PlaceUnknown
	}
	leftAlternatives := placeOriginAlternatives(left)
	rightAlternatives := placeOriginAlternatives(right)
	if len(leftAlternatives) == 1 && len(rightAlternatives) == 1 {
		return singleOriginPlaceRelationship(left, right)
	}
	joined := PlaceRelationship("")
	for _, leftAlternative := range leftAlternatives {
		for _, rightAlternative := range rightAlternatives {
			joined = joinPlaceRelationships(joined, singleOriginPlaceRelationship(leftAlternative, rightAlternative))
		}
	}
	return joined
}

// joinPlaceRelationships merges the relationships of alternative origins:
// agreement is retained, Unknown dominates, and any other disagreement can
// only be described as a potential overlap.
func joinPlaceRelationships(joined, next PlaceRelationship) PlaceRelationship {
	switch {
	case joined == "" || joined == next:
		return next
	case joined == PlaceUnknown || next == PlaceUnknown:
		return PlaceUnknown
	default:
		return PlacePotentiallyOverlapping
	}
}

// singleOriginPlaceRelationship walks the common projection prefix of two
// single-origin Places. Distinct stored fields, distinct exact constant
// indexes, statically disjoint slices and different union payload variants
// are disjoint; a union payload Place exists only under the active-variant
// proof of its match arm or is-test. Dynamic indexes and properties defer to
// a potential overlap, and a strict prefix contains the longer path.
func singleOriginPlaceRelationship(left, right Place) PlaceRelationship {
	if left.Root == "" || right.Root == "" {
		return PlaceUnknown
	}
	// Different known storage domains never overlap (P15-17).
	if left.StorageIdentity != 0 && right.StorageIdentity != 0 && left.StorageIdentity != right.StorageIdentity {
		return PlaceDisjoint
	}
	if left.RootID != 0 && right.RootID != 0 {
		if left.RootID != right.RootID {
			return PlaceDisjoint
		}
	} else if left.Root != right.Root {
		return PlaceDisjoint
	}
	if placeIsStaticallyEmpty(left) || placeIsStaticallyEmpty(right) {
		return PlaceDisjoint
	}
	limit := len(left.Projections)
	if len(right.Projections) < limit {
		limit = len(right.Projections)
	}
	potential := false
	for index := 0; index < limit; index++ {
		leftProjection := left.Projections[index]
		rightProjection := right.Projections[index]
		if leftProjection.Kind != rightProjection.Kind {
			if projectionsAreDisjointIndexAndSlice(leftProjection, rightProjection) || membersAreDisjoint(leftProjection, rightProjection) {
				return PlaceDisjoint
			}
			return PlacePotentiallyOverlapping
		}
		switch leftProjection.Kind {
		case PlaceField:
			if leftProjection.Name != rightProjection.Name {
				if leftProjection.Overlapping || rightProjection.Overlapping {
					return PlacePotentiallyOverlapping
				}
				return PlaceDisjoint
			}
		case PlaceProperty:
			// An accessor may touch any receiver storage unless its footprint
			// proves otherwise, so properties overlap at their receiver.
			if membersAreDisjoint(leftProjection, rightProjection) {
				return PlaceDisjoint
			}
			return PlacePotentiallyOverlapping
		case PlaceIndex:
			if projectionsAreSymbolicallyDisjoint(leftProjection, rightProjection) {
				return PlaceDisjoint
			}
			if leftProjection.DynamicIndex || rightProjection.DynamicIndex {
				potential = true
			} else if !placeConstantIndexesEqual(leftProjection.ConstantIndex, rightProjection.ConstantIndex) {
				return PlaceDisjoint
			}
		case PlaceSlice:
			if slicesAreStaticallyDisjoint(leftProjection, rightProjection) || projectionsAreSymbolicallyDisjoint(leftProjection, rightProjection) {
				return PlaceDisjoint
			}
			if !slicesAreStaticallyEqual(leftProjection, rightProjection) {
				// Child ranges are relative to these possibly different dynamic
				// origins, so they cannot establish disjoint absolute ranges.
				// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 27–30.
				return PlacePotentiallyOverlapping
			}
		case PlaceDereference:
			// Equal dereference paths share provenance in this initial model.
		case PlaceUnionPayload:
			if leftProjection.Name != rightProjection.Name {
				return PlaceDisjoint
			}
		}
	}
	switch {
	case potential:
		return PlacePotentiallyOverlapping
	case len(left.Projections) == len(right.Projections):
		return PlaceSame
	case len(left.Projections) < len(right.Projections):
		return PlaceContains
	default:
		return PlaceContainedBy
	}
}

// PlacesOverlap is the legacy boolean compatibility query. It delegates to
// Relationship; a Place without a resolved root keeps its historical
// non-overlapping answer because it names no tracked storage.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §16 "Legacy PlacesOverlap"
func PlacesOverlap(left, right Place) bool {
	if left.Root == "" || right.Root == "" {
		return false
	}
	return Relationship(left, right).MayOverlap()
}

func placeOriginAlternatives(place Place) []Place {
	primary := place
	primary.AlternativeOrigins = nil
	alternatives := []Place{primary}
	for _, alternative := range place.AlternativeOrigins {
		alternative.AlternativeOrigins = nil
		alternatives = append(alternatives, alternative)
	}
	return alternatives
}

// endsInProperty reports a Place that names a property. A reference its getter
// computes has its own origin and is not storage below the receiver.
// Rules: rules/declarations/properties.md — § 4; rules/memory/lifetime_analysis.md — § 28.
func (place Place) endsInProperty() bool {
	count := len(place.Projections)
	return count > 0 && place.Projections[count-1].Kind == PlaceProperty
}

func appendPlaceProjection(place Place, projection PlaceProjection) Place {
	place.Projections = append(place.Projections, clonePlaceProjection(projection))
	for index := range place.AlternativeOrigins {
		place.AlternativeOrigins[index].Projections = append(place.AlternativeOrigins[index].Projections, clonePlaceProjection(projection))
	}
	return place
}

func placeIsStaticallyEmpty(place Place) bool {
	for _, projection := range place.Projections {
		if projection.Kind == PlaceSlice && projection.SliceStart != nil && projection.SliceEnd != nil && projection.SliceStart.Cmp(projection.SliceEnd) >= 0 {
			return true
		}
	}
	return false
}

func slicesAreStaticallyDisjoint(left, right PlaceProjection) bool {
	return left.SliceEnd != nil && right.SliceStart != nil && left.SliceEnd.Cmp(right.SliceStart) <= 0 ||
		right.SliceEnd != nil && left.SliceStart != nil && right.SliceEnd.Cmp(left.SliceStart) <= 0
}

// slicesAreStaticallyEqual proves equality only from complete static bounds;
// unknown endpoints or dynamic identities supply no runtime equality proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 26–30.
func slicesAreStaticallyEqual(left, right PlaceProjection) bool {
	if left.DynamicRange != 0 || right.DynamicRange != 0 ||
		left.SliceStart == nil || left.SliceEnd == nil || right.SliceStart == nil || right.SliceEnd == nil {
		return false
	}
	return sliceBoundsEqual(left.SliceStart, right.SliceStart) && sliceBoundsEqual(left.SliceEnd, right.SliceEnd)
}

// sliceBoundsEqual compares two exact slice endpoints; unknown endpoints are
// equal only to each other.
func sliceBoundsEqual(left, right *big.Int) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Cmp(right) == 0
}

func projectionsAreDisjointIndexAndSlice(left, right PlaceProjection) bool {
	if left.Kind == PlaceSlice && right.Kind == PlaceIndex {
		return indexOutsideSlice(right, left) || projectionsAreSymbolicallyDisjoint(left, right)
	}
	if left.Kind == PlaceIndex && right.Kind == PlaceSlice {
		return indexOutsideSlice(left, right) || projectionsAreSymbolicallyDisjoint(left, right)
	}
	return false
}

func indexOutsideSlice(index, slice PlaceProjection) bool {
	if index.DynamicIndex {
		return false
	}
	return slice.SliceStart != nil && placeConstantIndexValue(index.ConstantIndex).Cmp(slice.SliceStart) < 0 ||
		slice.SliceEnd != nil && placeConstantIndexValue(index.ConstantIndex).Cmp(slice.SliceEnd) >= 0
}

func unionPayloadPlace(subject Place, variant string, payloadType Type, token lexer.Token) Place {
	// A union with custom free needs its payload when free runs, like a
	// struct's fields (destruction.md § 10.3).
	if subject.Type.CustomFree && subject.CustomFreeOwner == "" {
		subject.CustomFreeOwner = subject.Type.Name
		subject.CustomFreeOwnerPlace = subject.String()
	}
	subject = appendPlaceProjection(subject, PlaceProjection{
		Kind:  PlaceUnionPayload,
		Name:  variant,
		Token: token,
	})
	subject.Type = payloadType
	return subject
}

// resolvePlacePath derives a canonical frontend storage path and retains exact
// constant array indexes without host-width truncation.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §11 "Canonical Place" and §13 "Constant index representation"
//   - rules/memory/references.md — §28(4) provenance/projection tests
//   - rules/collections/collections.md — §8 "Indexing"
func (a *Analyzer) resolvePlacePath(expr ast.Expression) (Place, bool) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		if place, ok := a.implicitMemberPlace(expr); ok {
			return place, true
		}
		return a.rootPlace(expr.Value)
	case *ast.MemberExpression:
		// A type-qualified static member (`Registry.Default`) is its own
		// static storage root; a lexical value of the same spelling wins.
		// Rules: rules/declarations/static.md — §§ 5A, 6–8.
		if place, ok := a.typeAssociatedStaticPlace(expr); ok {
			return place, true
		}
		base, ok := a.resolvePlace(expr.Object)
		if !ok || expr.Property == nil {
			return Place{}, false
		}
		objectType := base.Type
		if objectType.Kind == ReferenceType {
			if objectType.Element == nil || base.endsInProperty() {
				return Place{}, false
			}
			base = a.canonicalDereferencePlace(expr.Object, base, objectType)
			objectType = *objectType.Element
		}
		// The guard owns an acquisition, not independently movable T storage.
		// Partial extraction needs a restoration/release proof; ordinary local
		// ownership alone does not establish that proof.
		// Rules: rules/concurrency/mutex.md — §§30(5),36(4–5).
		if isMutexGuardType(objectType) {
			base.PartialMoveSafe = false
		}
		objectType = mutexGuardMemberOwner(objectType)
		if property, ok := a.placeProperty(objectType, expr.Property.Value); ok {
			base = appendPlaceProjection(base, PlaceProjection{Kind: PlaceProperty, Name: expr.Property.Value, Overlapping: objectType.ForeignUnion, touched: touchedFields(property), Token: expr.Property.Token})
			base.Type = property.Type
			// rules/declarations/properties.md §8; rules/memory/borrowing.md §7:
			// an accessor cannot grant more authority than its receiver.
			base.Mutable = base.Mutable && property.HasSetter
			base.Addressable = false
			base.PartialMoveSafe = false
			return base, true
		}
		if fieldType, ok := lookupStructField(objectType, expr.Property.Value); ok {
			if !a.canAccessStructField(objectType, expr.Property.Value) {
				return Place{}, false
			}
			if _, customFree := a.customFreeDeclarations[objectType.Name]; customFree && base.CustomFreeOwner == "" {
				base.CustomFreeOwner = objectType.Name
				base.CustomFreeOwnerPlace = base.String()
			}
			base = appendPlaceProjection(base, PlaceProjection{Kind: PlaceField, Name: expr.Property.Value, Overlapping: objectType.ForeignUnion, Token: expr.Property.Token})
			base.Type = fieldType
			// Field declarations do not carry independent mutability. Preserve the
			// authority of the root or dereferenced access path: an immutable root
			// cannot be made writable merely by projecting one of its fields. The
			// implicit self root is the exception at body-analysis time: method
			// mutation is used to derive the receiver's mutable/exclusive contract,
			// which is then enforced at call sites.
			//
			// Rules: rules/memory/ownership.md — §8 "Field mutability and receiver authority".
			if base.Root == "self" {
				base.Mutable = true
				base.PartialMoveSafe = true
			}
			return base, true
		}
		if fieldType, ok := lookupRegisterField(objectType, expr.Property.Value); ok {
			base = appendPlaceProjection(base, PlaceProjection{Kind: PlaceField, Name: expr.Property.Value, Token: expr.Property.Token})
			base.Type = fieldType
			base.PartialMoveSafe = false
			return base, true
		}
		return Place{}, false
	case *ast.IndexExpression:
		// Indexing a returned slice projects its existing referent Place;
		// the call does not create an owning temporary array (P16 §§55,59–62).
		base, ok := a.indexSourcePlace(expr.Left)
		if !ok {
			return Place{}, false
		}
		containerType := base.Type
		if containerType.Kind == ReferenceType {
			if containerType.Element == nil || base.endsInProperty() {
				return Place{}, false
			}
			base = a.canonicalDereferencePlace(expr.Left, base, containerType)
			containerType = *containerType.Element
		} else if containerType.Kind == SliceType {
			base = a.canonicalSlicePlace(expr.Left, base)
			containerType = base.Type
		}
		containerType = dereferenceType(containerType)
		var elementType *Type
		if containerType.Kind == ArrayType || containerType.Kind == SliceType {
			elementType = containerType.Element
		} else if isCompilerKnownListType(containerType) {
			elementType = &containerType.TypeArgs[0]
		} else if isCompilerKnownMapType(containerType) {
			// collections.md § 14.4: an existing entry's value is a Place
			// keyed by the evaluated key.
			elementType = &containerType.TypeArgs[1]
		} else if containerType.Kind == VariadicPackType && containerType.Element != nil {
			if position, known := a.typePackConstantPosition(expr); known {
				if element, pack := typePackElementType(*containerType.Element, strconv.Itoa(position)); pack {
					elementType = &element
					// A `ref mut` element grants its referent; the pack itself
					// stays read-only (§38A(3)(5)).
					base.Mutable = element.Kind == ReferenceType && element.ReferenceMutable
				}
			}
			if _, heterogeneous := typePackElementType(*containerType.Element, "0"); !heterogeneous {
				// An element of a homogeneous pack may be observed and
				// borrowed, never changed (functions.md §§ 30-31, 34).
				elementType, base.Mutable = containerType.Element, false
			}
		}
		if elementType == nil {
			return Place{}, false
		}
		projection := a.indexPlaceProjection(expr)
		base.Projections = appendIndexProjection(base.Projections, projection)
		for index := range base.AlternativeOrigins {
			base.AlternativeOrigins[index].Projections = appendIndexProjection(base.AlternativeOrigins[index].Projections, projection)
		}
		base.Type = *elementType
		base.PartialMoveSafe = false
		return base, true
	case *ast.SliceExpression:
		if plan, ok := a.stringRanges[expr]; ok {
			return cloneSlicePlanPlace(plan.ViewPlace), true
		}
		base, ok := a.sliceSourcePlace(expr.Left, a.expressionTypes[expr.Left])
		if !ok {
			return Place{}, false
		}
		containerType := base.Type
		if containerType.Kind == ReferenceType {
			if containerType.Element == nil || base.endsInProperty() {
				return Place{}, false
			}
			base = a.canonicalDereferencePlace(expr.Left, base, containerType)
			containerType = *containerType.Element
		} else if containerType.Kind == SliceType {
			base = a.canonicalSlicePlace(expr.Left, base)
			containerType = base.Type
		}
		containerType = dereferenceType(containerType)
		element, contiguous := slicedElement(containerType)
		if !contiguous {
			return Place{}, false
		}
		projection := a.slicePlaceProjectionWithLength(expr, containerType, staticSliceExtent(base))
		// A full-open reborrow of an existing slice has exactly its source
		// range, even when the extent is dynamic. Retain the source's range
		// identities and every alternative instead of inventing a new one.
		// Fixed-array construction and explicit endpoints still project.
		// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§28,60–62,66–67.
		if containerType.Kind != SliceType || expr.Start != nil || expr.End != nil {
			base.Projections = appendSliceProjection(base.Projections, projection)
			for index := range base.AlternativeOrigins {
				base.AlternativeOrigins[index].Projections = appendSliceProjection(base.AlternativeOrigins[index].Projections, projection)
			}
		}
		base.Type = Type{Name: typeDisplayName(element) + "[]", Kind: SliceType, Element: &element}
		base.PartialMoveSafe = false
		return base, true
	default:
		return Place{}, false
	}
}

// canonicalDereferencePlace retains referent type and authority independently of
// whether the reference origin has a known canonical storage Place.
// Rules: rules/memory/reference_model.md — §§18-20;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §102.
func (a *Analyzer) canonicalDereferencePlace(expr ast.Expression, fallback Place, referenceType Type) Place {
	if origin, ok := a.referencePlaceOrigin(expr); ok {
		origin.Type = *referenceType.Element
		origin.Mutable = referenceType.ReferenceMutable
		origin.Addressable = true
		origin.PartialMoveSafe = false
		for index := range origin.AlternativeOrigins {
			origin.AlternativeOrigins[index].Type = *referenceType.Element
			origin.AlternativeOrigins[index].Mutable = referenceType.ReferenceMutable
			origin.AlternativeOrigins[index].Addressable = true
			origin.AlternativeOrigins[index].PartialMoveSafe = false
		}
		return origin
	}
	if a.referencePlaceOriginIsAmbiguous(expr) {
		fallback.ReferenceHolder, _ = borrowRootName(expr)
		fallback.AmbiguousProvenance = true
	}
	fallback.Projections = append(fallback.Projections, PlaceProjection{Kind: PlaceDereference, Token: expressionToken(expr)})
	fallback.RootKind = PlaceRootDeref
	fallback.Type = *referenceType.Element
	fallback.Mutable = referenceType.ReferenceMutable
	fallback.PartialMoveSafe = false
	return fallback
}

func (a *Analyzer) canonicalSlicePlace(expr ast.Expression, fallback Place) Place {
	if origin, ok := a.referencePlaceOrigin(expr); ok {
		origin.Type = fallback.Type
		origin.Mutable = fallback.Mutable
		origin.Addressable = true
		origin.PartialMoveSafe = false
		for index := range origin.AlternativeOrigins {
			origin.AlternativeOrigins[index].Type = fallback.Type
			origin.AlternativeOrigins[index].Mutable = fallback.Mutable
			origin.AlternativeOrigins[index].Addressable = true
			origin.AlternativeOrigins[index].PartialMoveSafe = false
		}
		return origin
	}
	if a.referencePlaceOriginIsAmbiguous(expr) {
		fallback.ReferenceHolder, _ = borrowRootName(expr)
		fallback.AmbiguousProvenance = true
	}
	return fallback
}

// typeAssociatedStaticPlace resolves `Type.Member` naming type-associated
// static storage, or `module.Name` naming another module's variable, to its static root Place, unless the object spelling is a
// lexical value.
// Rules: rules/declarations/static.md — §§ 5A(2), 6–8.
func (a *Analyzer) typeAssociatedStaticPlace(expr *ast.MemberExpression) (Place, bool) {
	if expr.Property == nil {
		return Place{}, false
	}
	if root, ok := expressionRootIdentifier(expr.Object); ok {
		if symbol, value := a.symbols.lookup(root); value && symbol.Storage != StorageOriginStatic || root == "self" {
			return Place{}, false
		}
	}
	symbol, ok := a.lookupStaticSymbolOnMember(expr)
	if !ok {
		return Place{}, false
	}
	if variable, qualified := a.moduleVariableOnMember(expr); qualified {
		// The declaration's token gives every module the same root identity.
		return a.symbolRootPlace(expr.Object.(*ast.Identifier).Value+"."+expr.Property.Value, variable), true
	}
	typeName, _ := a.staticMemberTypeName(expr)
	place, ok := a.rootPlace(typeName + "." + expr.Property.Value)
	if !ok || place.RootToken != symbol.Token {
		return Place{}, false
	}
	// The storage of two specializations is distinct (§ 14); sharing one root
	// identity here only makes their borrows conservatively overlap.
	place.Type = symbol.Type
	return place, true
}

// rootPlace builds the canonical root Place of a visible binding, carrying
// its stable compiler-owned root identity and binding-role kind next to the
// display name.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §10 "Stable place root identity" (revised 2026-10-03), §11 "Canonical Place"
func (a *Analyzer) rootPlace(name string) (Place, bool) {
	symbol, ok := a.symbols.lookup(name)
	if !ok {
		return Place{}, false
	}
	return a.symbolRootPlace(name, symbol), true
}

// symbolRootPlace is the root Place of one resolved binding.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 10-11.
func (a *Analyzer) symbolRootPlace(name string, symbol Symbol) Place {
	// The implicit receiver has no source parameter token. Its enclosing
	// callable declaration gives this invocation's self root an identity;
	// ordinary bindings and aliases retain their own declaration identities.
	if name == "self" && symbol.Token.Line == 0 {
		symbol.Token = a.currentFunctionMetadata.Token
	}
	return Place{
		Root: name, RootToken: symbol.Token, Type: symbol.Type,
		RootID:          a.placeRootID(symbol.Token),
		RootKind:        placeRootKindOf(name, symbol),
		StorageIdentity: a.rootStorageIdentity(symbol),
		StorageOrigin:   symbol.Storage,
		AddressSpace:    rootAddressSpace(symbol),
		Mutable:         a.canWriteThroughSymbol(symbol),
		Addressable:     true,
		PartialMoveSafe: symbol.Local && !symbol.ImplicitMember && !symbol.Volatile && symbol.Storage == StorageOriginAutomatic && name != "self",
	}
}

// placeRootID returns the identity of the binding declared at token,
// allocating identities in first-use order so one analysis assigns them
// deterministically. The identity follows the declaration, not the spelling:
// two bindings with the same name in sibling scopes are different roots.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §10 "Stable place root identity"
func (a *Analyzer) placeRootID(declaration lexer.Token) PlaceRootID {
	if declaration.Line == 0 {
		return 0
	}
	if a.placeRootIDs == nil {
		a.placeRootIDs = map[sourceTokenKey]PlaceRootID{}
	}
	key := sourceTokenLocation(declaration)
	if id, ok := a.placeRootIDs[key]; ok {
		return id
	}
	id := PlaceRootID(len(a.placeRootIDs) + 1)
	a.placeRootIDs[key] = id
	return id
}

// placeRootKindOf classifies the binding role of a root (revised § 10): the
// receiver and its implicit member aliases, parameters, module-level and
// static storage, and ordinary locals. The storage domain stays in
// StorageOrigin.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §10 (revised 2026-10-03)
//   - rules/memory/storage.md — § 3.4, § 5
func placeRootKindOf(name string, symbol Symbol) PlaceRootKind {
	switch {
	case name == "self" || symbol.ImplicitMember:
		return PlaceRootReceiver
	case symbol.Parameter:
		return PlaceRootParameter
	case !symbol.Local || symbol.Storage == StorageOriginStatic || symbol.Storage == StorageOriginThreadLocal:
		return PlaceRootStatic
	default:
		return PlaceRootLocal
	}
}

// borrowRecordMayOverlap decides whether an access to candidate conflicts
// with a recorded borrow through the canonical Relationship query. A record
// without a resolved Place conflicts with every Place of its root; a candidate
// without a resolved root names no tracked storage (§ 16 revised).
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §15 "Place relationship", §16 (revised 2026-10-03)
//   - rules/memory/borrowing.md — § 12(8), § 29(2)–(4)
func borrowRecordMayOverlap(candidate Place, record borrowRecord) bool {
	if record.Place.Root == "" {
		for _, alternative := range placeOriginAlternatives(candidate) {
			if alternative.Root == record.Root {
				return true
			}
		}
		return false
	}
	return placesMayOverlap(candidate, record.Place)
}

// placesMayOverlap is the tracked-storage form of Relationship used by
// correctness decisions: a Place without a resolved root names no tracked
// storage, and every other answer other than Disjoint is a possible overlap.
func placesMayOverlap(left, right Place) bool {
	if left.Root == "" && len(left.AlternativeOrigins) == 0 || right.Root == "" && len(right.AlternativeOrigins) == 0 {
		return false
	}
	return Relationship(left, right).MayOverlap()
}

func (a *Analyzer) inferPlaceBase(expr ast.Expression) (Type, expressionValue) {
	a.suppressPlaceRootRead++
	previous := a.placeBaseExpr
	a.placeBaseExpr = expr
	defer func() {
		a.suppressPlaceRootRead--
		a.placeBaseExpr = previous
	}()
	return a.inferExpression(expr)
}

// isPlaceBase reports whether expr is being inferred as the direct base of a
// longer Place path (`outer.inner` in `outer.inner.count`). Its owner-read
// borrow check is left to the full path, so borrowing or reading one field
// does not conflict with a mutable borrow of a disjoint sibling. Index
// expressions and call arguments inside the base are not the base and are
// still checked as reads.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 4(1–3), 6(1–7), 22
func (a *Analyzer) isPlaceBase(expr ast.Expression) bool {
	return expr != nil && a.placeBaseExpr == expr
}

// referentOfMovedHolder reports a Place reached through another holder whose
// origin root is itself a reference holder (a reference parameter): moving
// that holder (`let moved :<- pair`) transfers the borrow, not the referent,
// so the referent stays available through the new holder (references.md
// § 3.2(5)); the new holder's own availability is checked separately.
func (a *Analyzer) referentOfMovedHolder(place Place) bool {
	if place.ReferenceHolder == "" || place.ReferenceHolder == place.Root {
		return false
	}
	root, ok := a.symbols.lookup(place.Root)
	if ok && root.Type.Kind == ReferenceType {
		return true
	}
	// A reference carried by a field of a moved parameter refers to the
	// caller's storage as before.
	return ok && root.Parameter && slices.ContainsFunc(place.Projections, func(step PlaceProjection) bool { return step.Kind == PlaceDereference })
}

// checkPlaceAvailableForRead rejects reads of unavailable Places and retains
// the terminal action as the related source location.
//
// Rules:
//   - rules/control-flow/discard.md — §§5, 26, 37
//   - rules/tooling/diagnostics.md — §§7, 25
func (a *Analyzer) checkPlaceAvailableForRead(place Place, token lexer.Token) bool {
	movedAt, movedKey, partial, unavailable := a.unavailablePlace(place)
	if !unavailable {
		a.recordPlaceUse(place, token)
		return false
	}
	if partial && a.suppressPlaceRootRead > 0 {
		return false
	}
	if a.loopBackedgePlaces[movedKey] {
		a.addUnavailableOwnershipDiagnostic(place, movedKey, token, movedAt, diagnostics.ConditionallyUnavailableUse,
			"reinitialize "+movedKey+" before the next iteration, or move it out only after the loop",
			"place %s may be unavailable on a later loop iteration", place.String())
		return true
	}
	if isConditionallyUnavailable(a.availabilityStates[movedKey]) {
		a.reportConditionallyUnavailablePlace(place, movedKey, token, movedAt, false)
		return true
	}
	if partial {
		a.reportPartiallyUnavailablePlace(place, movedKey, token, movedAt, false)
		return true
	}
	reason := a.availabilityStates[movedKey].Reasons
	if a.reportConsumedResultProjectionUse(place, movedKey, token, movedAt, reason) {
		return true
	}
	a.reportDefinitelyUnavailablePlace(place, movedKey, token, movedAt)
	return true
}

// markPlaceUnavailable commits an accepted ownership end and its cleanup
// cancellation at the same canonical Place.
// Rules: rules/memory/ownership.md — §§10,23;
// rules/memory/destruction.md — §6.1(3).
func (a *Analyzer) markPlaceUnavailable(place Place, token lexer.Token, reason string) {
	a.recordOwnedCleanupCancellation(place, token, reason)
	a.noteAvailabilityEnd(place, token)
	if reason == "moved" {
		a.noteLambdaEnvironmentConsume(place, token)
	}
	key := place.String()
	a.availabilityStates[key] = unavailableState(reason, token)
	if place.Root == "self" {
		a.receiverFieldTypes[sourceTokenLocation(token)] = place.Type
	}
	if len(place.Projections) == 0 {
		a.noteSpawnHandleMove(place.Root, token)
	}
}

func (a *Analyzer) markPlaceAvailable(place Place) {
	key := place.String()
	for movedKey := range a.availabilityStates {
		if movedKey == key || strings.HasPrefix(movedKey, key+".") || strings.HasPrefix(movedKey, key+"[") {
			delete(a.availabilityStates, movedKey)
		}
	}
}

// clearRootPlaceState clears consumed masks on reinitialization and invalidates
// any discharged creation obligation belonging to the previous stored value.
// Rules: rules/memory/ownership.md §§5–6,20–21.
func (a *Analyzer) clearRootPlaceState(root string) {
	clearRootPlaceStateMaps(a.availabilityStates, root)
	if symbol, exists := a.symbols.lookup(root); exists {
		if symbol.ImplicitMember {
			clearRootPlaceStateMaps(a.availabilityStates, initializerFieldKey(root))
		}
		if _, creation := creationOwnerType(symbol.Type); creation {
			delete(a.closedResources, root)
		}
	}
}

func clearRootPlaceStateMaps(availabilityStates placeAvailabilityStates, root string) {
	for movedKey := range availabilityStates {
		if movedKey == root || strings.HasPrefix(movedKey, root+".") || strings.HasPrefix(movedKey, root+"[") {
			delete(availabilityStates, movedKey)
		}
	}
}

// indexPlaceProjection builds the index projection of one index expression: an
// exact arbitrary-precision constant index, or a dynamic index identified by
// its evaluated index expression (never its text). Both retain the P14 index
// type, signedness, exact fixed-array length and bounds-proof facts when Sema
// has resolved them.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 13-14
//   - rules/compiler/semantic_ir.md — §§ 10(8), 10(11)
func (a *Analyzer) indexPlaceProjection(expr *ast.IndexExpression) PlaceProjection {
	projection := PlaceProjection{Kind: PlaceIndex, DynamicIndex: true, Token: expressionToken(expr.Index)}
	if constant, ok := a.integerConstantValue(expr.Index); ok {
		projection.ConstantIndex = clonePlaceConstantIndex(constant)
		projection.DynamicIndex = false
	} else {
		location := sourceTokenLocation(expressionToken(expr.Index))
		projection.symbolic = a.symbolicIndexBounds(expr.Index)
		projection.DynamicIndexID = a.placeIdentities.dynamicIndex(fmt.Sprintf("index:%s:%d:%d", location.File, location.Line, location.Column))
	}
	if indexType, typed := a.expressionTypes[expr.Index]; typed {
		projection.IndexType = indexType
		projection.IndexSigned = indexType.Kind == IntType
	}
	if plan, planned := a.resolvedArrayIndexPlans[expr]; planned {
		projection.IndexType, projection.IndexSigned = plan.IndexType, plan.IndexSigned
		projection.ArrayLength = clonePlaceConstantIndex(plan.ArrayLength)
		projection.IndexProof = plan.ProofKind
	}
	a.recordSequenceProjection(expr, projection)
	return projection
}
