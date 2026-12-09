package sema

import (
	"sec/internal/diagnostics"
	"strings"
	"testing"
)

// The approved union has exactly two typed payloads, and initializer failures
// keep their declared E even when it is AllocationError or another wrapper.
// Rules: rules/memory/owner.md — §9(4); rules/errors/errorhandling.md — Amendment OwnerCreationError.
func TestOwnerCreationErrorTypes(t *testing.T) {
	const source = `module main
 enum InitError error { Invalid }
 type A OwnerCreationError[InitError]
 type B OwnerCreationError[AllocationError]
 type C OwnerCreationError[OwnerCreationError[InitError]]
 type Open OwnerCreationError[error]
 fn Inferred() void {
   let inferred := OwnerCreationError.Initialization(InitError.Invalid)
   discard inferred
 }
 fn Storage() OwnerCreationError[InitError] {
   return OwnerCreationError[InitError].Allocation(AllocationError.OutOfMemory)
 }
 fn Initializer() OwnerCreationError[AllocationError] {
   return OwnerCreationError[AllocationError].Initialization(AllocationError.OutOfMemory)
 }
 fn Generic[E: error](-> cause: E) OwnerCreationError[E] {
   return OwnerCreationError[E].Initialization(<-cause)
 }
 fn Forward[E: error](-> cause: E) Result[void, OwnerCreationError[E]] {
   return Err(OwnerCreationError[E].Initialization(<-cause))
 }
 `
	a, errors := analyzeSourceWithAnalyzer(t, source)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	template := newBuiltinTypes()["OwnerCreationError"]
	if !template.ErrorAssignable || !template.Intrinsic || template.Module != "core" || len(template.GenericConstraints) != 1 || template.GenericConstraints[0].Interface.Kind != ErrorRootType {
		t.Fatalf("template = %+v", template)
	}
	for name, want := range map[string]string{"A": "InitError", "B": "AllocationError", "C": "OwnerCreationError", "Open": "error"} {
		typ := a.Types()[name]
		if typ.Kind != UnionType || !typ.ErrorAssignable || len(typ.UnionVariants) != 2 || typ.UnionVariants[0].Name != "Allocation" || typ.UnionVariants[1].Name != "Initialization" {
			t.Fatalf("%s: %+v", name, typ)
		}
		if typ.UnionVariants[0].Payload.Name != "AllocationError" || typ.UnionVariants[1].Payload.Name != want {
			t.Fatalf("%s payloads = %+v", name, typ.UnionVariants)
		}
	}
	// New analyzer registrations must not share mutable generic/variant state.
	template.UnionVariants[0].Payload.Name = "Changed"
	if newBuiltinTypes()["OwnerCreationError"].UnionVariants[0].Payload.Name != "AllocationError" {
		t.Fatal("shared builtin state")
	}
}

// The error constraint is mandatory and variant constructors neither widen
// initializer errors nor silently reinterpret allocation failures.
// Rules: rules/memory/owner.md — §9(4); rules/declarations/generics.md — §15A.
func TestOwnerCreationErrorRejectsInvalidTypes(t *testing.T) {
	for _, source := range []string{
		"type Bad OwnerCreationError[int]",
		"type Bad OwnerCreationError[string]",
		"type Bad OwnerCreationError[decimal]",
		"fn Bad[E]() OwnerCreationError[E] { return OwnerCreationError[E].Initialization(42) }",
		"fn Bad() OwnerCreationError[InitError] { return OwnerCreationError[InitError].Initialization(AllocationError.OutOfMemory) }",
		"fn Bad() OwnerCreationError[InitError] { return OwnerCreationError[InitError].Allocation(InitError.Invalid) }",
	} {
		errors := analyzeSourceRaw(t, "module main\nenum InitError error { Invalid }\n"+source)
		if len(errors) == 0 {
			t.Fatalf("invalid accepted: %s", source)
		}
		if !strings.Contains(errors[0].Message, "error") && !strings.Contains(errors[0].Message, "Allocation") && !strings.Contains(errors[0].Message, "InitError") {
			t.Fatal(errors)
		}
	}
}

// A move-only initializer error stays owned inside Initialization; constructing
// that wrapper does not copy or discard its payload, nor relabel it Allocation.
// Rules: rules/memory/owner.md — §9(4); rules/memory/ownership.md — Transfers;
// rules/errors/errorhandling.md — §3.5, Amendment OwnerCreationError.
func TestOwnerCreationErrorOwnership(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzer(t, `module main
 type Handle struct { id: int, }
 impl Handle { free {} }
 type OwnedError union error { Held(Handle) Empty }
 fn Wrap(-> cause: OwnedError) OwnerCreationError[OwnedError] {
   return OwnerCreationError[OwnedError].Initialization(<-cause)
 }
 fn Nested() OwnerCreationError[OwnerCreationError[AllocationError]] {
   return OwnerCreationError[OwnerCreationError[AllocationError]].Initialization(
     OwnerCreationError[AllocationError].Initialization(AllocationError.OutOfMemory))
 }
 `)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	found, nested := false, false
	for expr := range a.resolvedUnionConstructions {
		plan, ok := a.ResolvedUnionConstructionOf(expr)
		if !ok || plan.UnionType.Name != "OwnerCreationError" {
			continue
		}
		if plan.VariantName != "Initialization" || plan.VariantIndex != 1 || len(plan.PayloadPreparation) != 1 {
			t.Fatalf("wrong initializer classification: %+v", plan)
		}
		payload := plan.PayloadPreparation[0]
		if payload.Type.Name == "OwnedError" {
			found = true
			if !MoveOnly(plan.UnionType) || TriviallyDestructible(plan.UnionType) || payload.Transfer == nil || payload.Transfer.Action != TransferMove || payload.Transfer.OwnershipAfter != TransferMoved {
				t.Fatalf("lost ownership: %+v", payload)
			}
		}
		if payload.Type.Name == "OwnerCreationError" {
			nested = true
		}
	}
	if !found || !nested {
		t.Fatal("missing owned/nested typed initialization facts", found, nested)
	}
}

// Compiler-known names cannot be spoofed, and analyzer instances do not share
// mutable union-template payload metadata.
// Rules: rules/memory/owner.md — §9(4); rules/types/types.md — Compiler-known types.
func TestOwnerCreationErrorIdentity(t *testing.T) {
	errors := analyzeSourceRaw(t, "module main\ntype OwnerCreationError struct { value: int, }\n")
	if len(errors) != 1 || errors[0].ID != diagnostics.ReservedDeclarationName {
		t.Fatal(errors)
	}
	first, second := NewAnalyzer(), NewAnalyzer()
	first.types["OwnerCreationError"].UnionVariants[0].Payload.Name = "Changed"
	first.types["OwnerCreationError"].UnionVariants[0].Payload.EnumValues[0] = "Changed"
	first.types["OwnerCreationError"].UnionVariants[0].Payload.EnumConsts["OutOfMemory"].Value.SetInt64(99)
	if second.types["OwnerCreationError"].UnionVariants[0].Payload.Name != "AllocationError" || second.types["OwnerCreationError"].UnionVariants[0].Payload.EnumValues[0] != "OutOfMemory" || second.types["OwnerCreationError"].UnionVariants[0].Payload.EnumConsts["OutOfMemory"].Value.Int64() != 0 {
		t.Fatal("shared analyzer template")
	}
}
