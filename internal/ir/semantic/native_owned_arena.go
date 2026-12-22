package semantic

import (
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/sema"
	"strings"
)

// programMentionsArena reports whether any source of the program names the
// Arena builtin, as an identifier or a type reference. Every Arena value
// comes from such a spelling (a constructor, a parameter or field type, an
// alias or a generic argument), so a program without one has no owned Arena
// and keeps the pre-P17 native shape.
// Rules: rules/memory/arena.md — §§ 5, 7, 46.
func programMentionsArena(program *ast.Program) bool {
	found := false
	for _, statement := range program.Statements {
		_ = walk.Inspect(statement, func(node any) error {
			switch node := node.(type) {
			case *ast.Identifier:
				found = found || node.Value == "Arena"
			case *ast.TypeReference:
				found = found || node.NameToken.Lexeme == "Arena"
			}
			return nil
		})
		if found {
			return true
		}
	}
	return false
}

// lowersOwnership reports whether this build produces the P17 ownership and
// cleanup operations: from package 17, or earlier with
// BuildOptions.NativeOwnedArena in a program that names an Arena or with
// BuildOptions.NativeDynamicArrays in a module that spells `T[]`. Below
// package 17 every other destructible type keeps its own package boundary,
// so the only owned values the early admission meets are Arenas and arrays; a
// destruction the native track cannot lower stops at the lowering-support
// gate instead of being skipped.
// Rules: rules/memory/arena.md — § 46; rules/memory/destruction.md — §§ 6, 13;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 38-44.
func (b *builder) lowersOwnership() bool {
	return b.maxPackage >= ownershipLoweringPackage || b.nativeOwnedArena || b.nativeDynamicArrays
}

// arenaReference reports a `ref Arena` or `ref mut Arena` source type.
// Rules: rules/memory/arena.md — §§ 4.2, 51, 68.
func arenaReference(t sema.Type) bool {
	return t.Kind == sema.ReferenceType && t.Element != nil && t.Element.Kind != sema.ReferenceType && t.Element.Name == "Arena"
}

// arenaReferenceParameter reports a parameter that borrows an Arena by
// reference, spelled as a reference type or a ref/ref mut parameter.
// Rules: rules/memory/arena.md — §§ 4.2, 51, 68; rules/declarations/functions.md — § 38A.
func arenaReferenceParameter(parameter sema.FunctionParameter) bool {
	if arenaReference(parameter.Type) {
		return true
	}
	return (parameter.Ref || parameter.MutableRef) && parameter.Type.Kind != sema.ReferenceType && parameter.Type.Name == "Arena"
}

// nativeArenaReference admits, below package 15, the narrow P26-07 slice
// of address-only references the native build lowers: a proven borrow of a
// whole Arena Place (an explicit `ref`/`ref mut` of a local or an implicit
// reborrow of an Arena reference parameter), never a temporary, a
// projection or a dynamically checked reference.
// Rules: rules/memory/reference_model.md — § 13; rules/memory/arena.md — §§ 51, 68;
// rules/mlir/packages/sec-mlir-dialect_package19.md — § 106.
func (fb *functionBuilder) nativeArenaReference(expr ast.Expression) bool {
	if !fb.owner.nativeOwnedArena {
		return false
	}
	plan, ok := fb.owner.analyzer.ResolvedReferencePlanOf(expr)
	if !ok || plan.Temporary || len(plan.Place.Projections) != 0 || plan.Place.Type.Kind == sema.ReferenceType || plan.Place.Type.Name != "Arena" {
		return false
	}
	return plan.Facts.Validity == sema.ReferenceValidityProven
}

// nativeArenaNewReferent reports an element type whose Arena.New the native
// build lowers: a bool, integer, float, decimal, char, rune or string, a
// payload-free enum (its integer carrier), or a non-empty fixed array or a
// struct or union whose elements, fields or payloads are such
// referents in turn. The allocation zeroes
// the bytes; a canonical default that is not the all-zero representation is
// written over them before the reference is published (arena.md §§ 19,
// 24-25; default_values.md).
// Rules: rules/memory/arena.md — §§ 19, 20, 24-26.
func nativeArenaNewReferent(t sema.Type) bool {
	return nativeArenaNewReferentVisiting(t, map[string]bool{})
}

// nativeArenaNewReferentVisiting is nativeArenaNewReferent with the structs
// on the current path, so a recursive declaration is never admitted.
// Rules: rules/memory/arena.md — §§ 19, 24-26.
func nativeArenaNewReferentVisiting(t sema.Type, visiting map[string]bool) bool {
	switch t.Kind {
	case sema.BoolType, sema.IntType, sema.UintType, sema.FloatType, sema.CharType, sema.RuneType, sema.StringType, sema.DecimalType:
		return true
	case sema.UnionType:
		if len(t.UnionVariants) == 0 || visiting[t.Name] {
			return false
		}
		visiting[t.Name] = true
		defer delete(visiting, t.Name)
		for _, variant := range t.UnionVariants {
			if variant.Payload != nil && !nativeArenaNewReferentVisiting(*variant.Payload, visiting) {
				return false
			}
			for _, field := range variant.PayloadFields {
				if !nativeArenaNewReferentVisiting(field.Type, visiting) {
					return false
				}
			}
		}
		return true
	case sema.EnumType:
		return !t.AssociatedEnum && len(t.UnionVariants) == 0 && (t.EnumCarrier == nil || t.EnumCarrier.Kind == sema.IntType || t.EnumCarrier.Kind == sema.UintType)
	case sema.ArrayType:
		length, fixed := sema.FixedArrayLength(t)
		return fixed && length.Sign() > 0 && t.Element != nil && nativeArenaNewReferentVisiting(*t.Element, visiting)
	case sema.StructType:
		if len(t.Fields) == 0 || visiting[t.Name] {
			return false
		}
		visiting[t.Name] = true
		defer delete(visiting, t.Name)
		for _, field := range t.Fields {
			if !nativeArenaNewReferentVisiting(field.Type, visiting) {
				return false
			}
		}
		return true
	}
	return false
}

// arenaDefaultIsZero reports a canonical default whose representation is
// all-zero bytes, which the zeroing allocation already establishes: false,
// integer zero, a positive float zero, the empty string, and structs and fixed arrays of
// such values. Any other default (a range or membership lower bound, an
// explicit type default, an enum member) is written after the allocation
// (arena.md §§ 24-25).
// Rules: rules/memory/arena.md — §§ 24-25; rules/types/default_values.md — §§ 20-23.
func arenaDefaultIsZero(resolution sema.DefaultResolution) bool {
	switch resolution.Kind {
	case sema.PrimitiveDefault, sema.NamedDefault, sema.RangeDefault, sema.MembershipDefault, sema.ExplicitTypeDefault:
		value := resolution.Value
		switch value.Kind {
		case sema.BoolType:
			return !value.Bool
		case sema.IntType, sema.UintType, sema.CharType, sema.RuneType:
			return value.Integer != nil && value.Integer.Sign() == 0
		case sema.FloatType:
			return value.Exact != nil && value.Exact.Sign() == 0 && !strings.HasPrefix(value.Lexeme, "-")
		case sema.StringType:
			// An empty string needs no storage: null data and zero bytes.
			return value.String == ""
		}
		return false
	case sema.StructDefault:
		for _, field := range resolution.Fields {
			if !arenaDefaultIsZero(field.Value) {
				return false
			}
		}
		return true
	case sema.ArrayDefault:
		return resolution.ArrayElementDefault != nil && arenaDefaultIsZero(*resolution.ArrayElementDefault)
	}
	return false
}

// nativeArenaNewReferents collects, for BuildOptions.NativeOwnedArena, the
// element type names of every completely planned Arena.New[T] whose
// referent nativeArenaNewReferent admits. Their `ref mut T` is the
// dynamic-epoch reference {address, domain, epoch} of layout.md § 22(6),
// the only non-Arena reference the native build interns; the operation
// gate (nativeOwnedArenaOperation) still admits only a fixed owned Arena
// created in the same function and names every other New as its boundary.
// Rules: rules/memory/layout.md — § 22(6); rules/memory/arena.md — §§ 18, 20;
// rules/memory/reference_model.md — §§ 33-34.
func nativeArenaNewReferents(program *ast.Program, analyzer *sema.Analyzer) map[string]bool {
	referents := map[string]bool{}
	for _, statement := range program.Statements {
		_ = walk.Inspect(statement, func(node any) error {
			call, ok := node.(*ast.CallExpression)
			if !ok {
				return nil
			}
			plan, planned := analyzer.ResolvedArenaOperationPlanOf(call)
			if !planned || plan.Operation != sema.ArenaOperationNew || len(plan.Unresolved) != 0 || !nativeArenaNewReferent(plan.ElementType) {
				return nil
			}
			referents[plan.ElementType.Name] = true
			return nil
		})
	}
	return referents
}

// nativeArenaNewReference reports a `ref mut T` source type whose referent
// nativeArenaNewReferents admitted for this program.
// Rules: rules/memory/layout.md — § 22(6); rules/memory/arena.md — § 20(3).
func (b *builder) nativeArenaNewReference(t sema.Type) bool {
	return b.nativeOwnedArena && t.Kind == sema.ReferenceType && t.ReferenceMutable && t.Element != nil && b.nativeArenaReferents[t.Element.Name] && nativeArenaNewReferent(*t.Element)
}

// nativeArenaNewUse admits, below package 15, a read or write of the whole
// referent, or of a stored field and fixed-array element path below it, through the dynamic-epoch
// reference of a native Arena.New[T]: the use is validated with
// ref.is-valid against the Arena domain's current epoch and fails with
// InvalidReferenceGeneration otherwise (reference_model.md § 45).
// Rules: rules/memory/reference_model.md — §§ 33-34, 45;
// rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 44-52.
func (fb *functionBuilder) nativeArenaNewUse(expr ast.Expression) bool {
	if !fb.owner.nativeOwnedArena {
		return false
	}
	use, ok := fb.owner.referenceUseOf(expr)
	if !ok || (use.Kind != sema.ReferenceUseRead && use.Kind != sema.ReferenceUseWrite) {
		return false
	}
	if use.Facts.Validity != sema.ReferenceValidityDynamicEpoch || use.Facts.Provenance != sema.ReferenceProvenanceArena || !nativeArenaNewReferent(use.Place.Type) {
		return false
	}
	for _, projection := range use.Place.Projections {
		if projection.Kind != sema.PlaceField && projection.Kind != sema.PlaceDereference && projection.Kind != sema.PlaceIndex {
			return false
		}
	}
	holder, _ := referencePath(expr)
	if holder == nil {
		return false
	}
	held, typed := fb.owner.analyzer.ResolvedTypeOf(holder)
	return typed && held.Kind == sema.ReferenceType && held.Element != nil && fb.owner.nativeArenaReferents[held.Element.Name] &&
		nativeArenaNewReferent(*held.Element)
}
