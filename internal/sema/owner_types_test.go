package sema

import (
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"strings"
	"testing"
)

// Owner and PreparedOwner are non-defaultable MoveOnly opaque carriers; their
// payload may contain borrows without becoming an immediate borrowed payload.
// Rules: rules/memory/owner.md — §§2-3,4(5),9(1),(6).
func TestOwnerTypes(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzer(t, `module main
 type Borrowed struct { value: ref int, }
 type A Owner[int]
 type B PreparedOwner[Borrowed]
 type Box[T] struct { owner: Owner[T], }
 type Ready Box[Borrowed]
 fn Pass[T](-> value: Owner[T]) Owner[T] { return <-value }
 fn Reserve[T](-> value: PreparedOwner[T]) PreparedOwner[T] { return <-value }
 fn Read(value: ref Owner[int]) void { discard value}
 fn Use(-> value: Owner[int]) Owner[int] { return Pass[int](<-value) }
 `)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	for _, name := range []string{"A", "B", "Ready"} {
		typ := a.Types()[name]
		if !MoveOnly(typ) || IsDefaultable(typ) || TriviallyDestructible(typ) {
			t.Fatalf("%s: copy=%v default=%v trivial=%v", name, CopyClassificationOf(typ), IsDefaultable(typ), TriviallyDestructible(typ))
		}
	}
	for _, name := range []string{"Owner", "PreparedOwner"} {
		typ := a.Types()[name]
		if typ.Module != "core" || !typ.Intrinsic || len(typ.Fields) != 0 || len(typ.GenericParameters) != 1 {
			t.Fatal(typ)
		}
	}
}

// Immediate references remain invalid after aliases, nested type instantiation,
// function signature substitution and forwarded body-local generic uses.
// Rules: rules/memory/owner.md — §3(4); rules/declarations/generics.md — specialization validity.
func TestOwnerTypesRejectReferencePayloads(t *testing.T) {
	for _, source := range []string{
		"type Bad Owner[ref int]",
		"type Box[T] struct {}\nimpl Box[T] { fn Validate() void { let mut value: Option[PreparedOwner[T]] } }\nfn Bad(value: Box[ref int]) void { value.Validate() }",
		"interface View {}\ntype Bad Owner[View]",
		"fn Generic[T]() void { let mut value: Option[Owner[T]] }\nfn Bad() void { Generic[void]() }",
		"type Bad PreparedOwner[ref mut int]",
		"type Borrow ref int\ntype Bad Owner[Borrow]",
		"type Box[T] struct { item: Owner[T], }\ntype Bad Box[ref int]",
		"fn Inner[T]() void { let mut value: Option[Owner[T]] }\nfn Outer[U]() void { Inner[U]() }\nfn Bad() void { Outer[ref int]() }",
		"fn Generic[T](value: T) Option[Owner[T]] { return None }\nfn Bad(value: ref int) void { let r := Generic[ref int](value) }",
	} {
		errors := analyzeSourceRaw(t, "module main\n"+source)
		found := false
		for _, e := range errors {
			if e.ID == diagnostics.InvalidOwnerType && e.Help != "" {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: %v", source, errors)
		}
	}
}

// No null/default/empty constructor, pointer/reference conversion, user-visible
// representation field or ordinary copy can forge an owning carrier.
// Rules: rules/memory/owner.md — §§2(5)-(6),3,4(5),9(1).
func TestOwnerTypesRejectFabrication(t *testing.T) {
	for _, source := range []string{
		"fn Bad() void { let mut value: Owner[int] }",
		"fn Bad() void { let mut value: PreparedOwner[int] }",
		"fn Bad() void { let value := Owner[int] {} }",
		"fn Bad() void { let value := PreparedOwner[int]() }",
		"fn Bad(pointer: RawPtr[int]) void { let value := Owner[int](pointer) }",
		"fn Bad(value: ref int) void { let owner := PreparedOwner[int](value) }",
		"fn Bad() void { let value: Owner[int] := null }",
		"fn Bad(value: Owner[int]) void { let copy := value }",
		"fn Bad(value: Owner[int]) int { return value.ptr }",
		"type Owner struct {}",
		"type PreparedOwner struct {}",
	} {
		if errors := analyzeSourceRaw(t, "module main\n"+source); len(errors) == 0 {
			t.Fatalf("forgery accepted: %s", source)
		}
	}
}

// Ordinary moves remain source-consuming and approved producer/member syntax
// is not fabricated by implementing the type surface.
// Rules: rules/memory/owner.md — §§2(5),4(5),5; rules/memory/ownership.md — Moves.
func TestOwnerTypesMoveOnce(t *testing.T) {
	for _, name := range []string{"Owner", "PreparedOwner"} {
		errors := analyzeSourceRaw(t, "module main\nfn Take(-> value: "+name+"[int]) void {}\nfn Bad(-> first: "+name+"[int]) void {\n Take(<-first)\n Take(<-first)\n}")
		if len(errors) == 0 || !strings.Contains(errors[0].Message, "first") {
			t.Fatal(name, errors)
		}
	}
}

// Opaque carriers never resolve to a fabricated empty-struct size. Their target
// representation remains an explicit unsupported boundary owned by layout.
// Rules: rules/memory/owner.md — §§2(2),11(1); rules/memory/layout.md — §25(6).
func TestOwnerTypesOpaqueLayout(t *testing.T) {
	resolver, err := layout.NewResolver(layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: "test", PointerWidthBits: 64, Endianness: layout.LittleEndian}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Owner", "PreparedOwner"} {
		typ := builtinOwnerType(name)
		typ.TypeArgs = []Type{{Name: "int", Kind: IntType}}
		resolved := resolver.Resolve(LayoutRequirementOf(typ))
		if resolved.Completeness != layout.LayoutUnsupported || resolved.SizeBytes != nil {
			t.Fatalf("invented owner layout: %+v", resolved)
		}
	}
}

// The carriers have explicit termination plans: Owner destroys its payload
// through the payload's plan and PreparedOwner terminates without a payload,
// so a trivially destructible payload's cleanup is provably panic-free.
// Rules: rules/memory/owner.md — §§2(1),(5),(7),4(5),6(3),6(7)–(8); rules/memory/destruction.md — §29(6).
func TestOwnerTypesCleanupBoundary(t *testing.T) {
	for _, name := range []string{"Owner", "PreparedOwner"} {
		typ := builtinOwnerType(name)
		typ.TypeArgs = []Type{{Name: "int", Kind: IntType}}
		set := ResolveDestructionPlans(typ)
		root, _ := set.Plan(set.Root)
		// Owner termination (owner.md §§2(7), 6(3), 6(7)–(8)): an explicit
		// owner/prepared-owner plan replaced the earlier unsupported boundary.
		want := DestructionOwner
		if name == "PreparedOwner" {
			want = DestructionPreparedOwner
		}
		if root.Kind != want {
			t.Fatal(root)
		}
		errors := analyzeSourceRaw(t, "module main\n@noPanic\nfn Drop(-> value: "+name+"[int]) void {}\n")
		for _, e := range errors {
			if e.ID == diagnostics.NoPanicViolation {
				t.Fatal(name, "cleanup of a trivially destructible payload is panic-free", errors)
			}
		}
	}
}
