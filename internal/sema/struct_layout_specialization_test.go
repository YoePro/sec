package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A generic-dependent layout modifier argument is evaluated for each
// concrete specialization under the active plan, recorded per
// specialization, and rejected at the instantiation that makes it invalid.
//
// Rules:
//   - rules/compiler/compile_time_evaluation.md — § 4(6)
//   - rules/declarations/struct.md — § 15A(2)-(5)
func TestGenericDependentLayoutModifiersAreSpecialized(t *testing.T) {
	a, errs := analyzeLayoutModifiers(t, `module main

type Wide struct minAlign(int64.SizeOf) {
    a: int32,
    b: int32 byteOffset(int32.SizeOf),
}

type Box[T] struct minAlign(T.SizeOf * 2) {
    v: T,
}

type Pad[T] struct {
    a: byte,
    v: T byteOffset(T.SizeOf + 1),
}

type Odd[T] struct pack(T.SizeOf * 3) {
    v: T,
}

fn main() void {
    let w: Wide := Wide{a: 1, b: 2}
    discard w
    let small: Box[int32] := Box[int32]{v: 3}
    discard small
    let large: Box[int64] := Box[int64]{v: 4}
    discard large
    let bytes: Pad[byte] := Pad[byte]{a: 1, v: 2}
    discard bytes
    let words: Pad[int32] := Pad[int32]{a: 1, v: 2}
    discard words
    let triple: Odd[int64] := Odd[int64]{v: 5}
    discard triple
}
`)
	wide, ok := a.StructLayoutModifiersOf(a.types["Wide"])
	if !ok || wide.MinAlign == nil || wide.MinAlign.Int64() != 8 || wide.Fields["b"].ByteOffset == nil || wide.Fields["b"].ByteOffset.Int64() != 4 {
		t.Fatalf("type-form SizeOf arguments = %+v, %v", wide, ok)
	}
	template := a.types["Box"]
	if _, ok := a.StructLayoutModifiersOf(template); ok {
		t.Fatal("an unspecialized template must not report generic-dependent modifiers")
	}
	for _, tc := range []struct {
		argument string
		want     int64
	}{{"int32", 8}, {"int64", 16}} {
		instance := template
		instance.TypeArgs = []Type{a.types[tc.argument]}
		instance = a.instantiateGenericType(instance)
		facts, ok := a.StructLayoutSpecializationOf(instance)
		if !ok || facts.MinAlign == nil || facts.MinAlign.Int64() != tc.want {
			t.Fatalf("Box[%s] minAlign = %+v, %v; want %d", tc.argument, facts, ok, tc.want)
		}
		if viaOf, ok := a.StructLayoutModifiersOf(instance); !ok || viaOf.MinAlign.Int64() != tc.want {
			t.Fatalf("StructLayoutModifiersOf(Box[%s]) = %+v, %v", tc.argument, viaOf, ok)
		}
	}
	fact, ok := a.StructLayoutModifierAt("layout.sec", 8, 20)
	if !ok || fact.Spelling != "minAlign(T.SizeOf * 2)" || len(fact.Specializations) != 2 ||
		fact.Specializations[0] != "Box[int32]: 8" || fact.Specializations[1] != "Box[int64]: 16" {
		t.Fatalf("dependent hover fact = %+v, %v", fact, ok)
	}

	conflicts := layoutDiagnostics(errs, diagnostics.StructLayoutModifierConflict)
	if len(conflicts) != 1 || !strings.Contains(conflicts[0], "in specialization Pad[int32]: byteOffset(5) of field v violates its required alignment of 4 bytes") {
		t.Fatalf("S1303 = %q (all: %+v)", conflicts, errs)
	}
	invalid := layoutDiagnostics(errs, diagnostics.StructLayoutModifierInvalidArgument)
	if len(invalid) != 1 || !strings.Contains(invalid[0], "in specialization Odd[int64]: pack(24) is not a positive power of two") {
		t.Fatalf("S1301 = %q (all: %+v)", invalid, errs)
	}
	for _, err := range errs {
		switch err.ID {
		case diagnostics.StructLayoutModifierConflict:
			if err.Line != 30 || err.PreviousLine != 14 {
				t.Fatalf("S1303 must be at the Pad[int32] reference and relate the modifier: %+v", err)
			}
		case diagnostics.StructLayoutModifierInvalidArgument:
			if err.Line != 32 || err.Column != 17 || err.PreviousLine != 17 {
				t.Fatalf("S1301 must be at the Odd[int64] reference and relate the modifier: %+v", err)
			}
		}
	}
	if len(errs) != 2 {
		t.Fatalf("unexpected diagnostics: %+v", errs)
	}
}
