package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// MD137 T09-T12: empty set forms and aggregate defaults do not require an
// element default, allocate, panic or block. Generic instances keep capacity.
// Rules: rules/types/default_values.md — §§20,31A; rules/collections/collections.md — §15.1A.
func TestEmptySetDefaults(t *testing.T) {
	const source = `module main
 type Holder[T] struct { dynamic: set[T], bounded: set[T, 3], }
 fn Defaults[T]() void {
   let mut dynamic: set[T]
   discard dynamic
   let mut bounded: set[T, 3]
   discard bounded
   let mut holder: Holder[T]
   discard holder
   let omitted := Holder[T] {}
   discard omitted
   let explicit := set[T] {}
   discard explicit
   let contextual: set[T, 3] := {}
   discard contextual
 }
 // Ending set[T] ends its T values, so only a concrete element proves effects.
 @noAlloc
 @noPanic
 @noBlock
 fn Concrete() void {
   let mut dynamic: set[int]
   discard dynamic
   let mut holder: Holder[int]
   discard holder
   let contextual: set[int, 3] := {}
   discard contextual
 }
 fn Use() void {
   Concrete()
   Defaults[fn() void]() }
 `
	_, errors := analyzeSourceWithAnalyzer(t, source)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	element := Type{Kind: FunctionType, Name: "fn() void"}
	if IsDefaultable(element) {
		t.Fatal("element must be nondefaultable")
	}
	for _, capacity := range [][]int64{nil, {3}} {
		typ := Type{Name: "set", Kind: StructType, TypeArgs: []Type{element}, ConstArgs: capacity}
		result := DefaultValueOf(typ)
		if result.Kind != EmptySetDefault || len(result.Elements) != 0 || len(result.Fields) != 0 || result.ArrayElementDefault != nil {
			t.Fatalf("default = %+v", result)
		}
		literal, ok := defaultExpression(result, typ, lexer.Token{}).(*ast.SetLiteral)
		if !ok || len(literal.Elements) != 0 {
			t.Fatalf("synthesized = %#v", literal)
		}
		text, kind, ok := DefaultValuePreview(typ, 8)
		if !ok || kind != EmptySetDefault || text == "" {
			t.Fatalf("preview = %q %s %v", text, kind, ok)
		}
	}
}

// Capacity validation and the independent map/list defaults are preserved.
// Rules: rules/types/default_values.md — §31A; rules/collections/collections.md — §15.
func TestEmptySetDefaultBoundaries(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
 fn Bad() void { let mut invalid: set[int, 0] }
 `)
	if len(errors) == 0 {
		t.Fatal("zero capacity accepted")
	}
	if isDefaultableEmptySetType(Type{Name: "set", Kind: StructType}) || isDefaultableEmptySetType(Type{Name: "map", Kind: StructType, TypeArgs: []Type{{Kind: IntType}}}) {
		t.Fatal("malformed or unrelated collection accepted")
	}
}

// Named contracts still constrain defaults and explicit empty values. Nested
// defaults preserve both the element and capacity and never default a member.
// Rules: rules/types/default_values.md — §§20,31A, "Defaults and contracts".
func TestEmptySetDefaultNamedContracts(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzer(t, `module main
 type Empty set[fn() void, 3] exactLen 0
 type Present set[int] minLen 1
 type Holder struct { items: Empty, }
 fn Good() void {
   let mut e: Empty
   let empty: Empty := {}
   let h := Holder {}
 }
 fn Bad() void {
   let mut missing: Present
   let invalid: Present := {}
 }
 `)
	if len(errors) != 2 {
		t.Fatalf("want missing default and zero-length contract diagnostics, got %v", errors)
	}
	if !strings.Contains(errors[0].Message, "requires an initializer") || errors[1].ID != diagnostics.ValueViolatesContract {
		t.Fatal(errors)
	}
	if IsDefaultable(a.Types()["Present"]) {
		t.Fatal("invalid constrained default")
	}
	holder := DefaultValueOf(a.Types()["Holder"])
	if holder.Kind != StructDefault || len(holder.Fields) != 1 || holder.Fields[0].Value.Kind != EmptySetDefault {
		t.Fatalf("holder = %+v", holder)
	}
}
