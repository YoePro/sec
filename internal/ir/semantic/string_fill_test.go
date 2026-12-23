package semantic

import (
	"strings"
	"testing"

	"sec/internal/sema"
)

// A string fill evaluates its fragment and count once and repeats the fragment
// in one fallible materialization, whose failure is
// CollectionError.AllocationFailed; a constant zero count allocates nothing.
// Rules: rules/compiler/compiler_known_members.md — § 50(2).
func TestStringFillSemanticIR(t *testing.T) {
	module, err := hostedModule(t, `module main

fn Repeat(text: string, n: uint) Result[string, CollectionError] {
    return Ok(try fill(text, n))
}

fn Empty() Result[string, CollectionError] {
    return Ok(try fill("ab", 0))
}

fn main() int {
    return 0
}
`, 19)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for index := range block.Operations {
				op := &block.Operations[index]
				if op.Kind == OpPanic {
					t.Fatal("a string fill reached a panic endpoint")
				}
				if op.Kind != OpStringMaterialize {
					continue
				}
				found++
				if len(op.Operands) != 3 || op.StringMaterialization.Segments[1] != sema.StringConcatRepeatCount {
					t.Fatalf("unexpected materialization: %+v", op.StringMaterialization)
				}
				op.StringMaterialization.Segments[0], op.StringMaterialization.Segments[1] = op.StringMaterialization.Segments[1], op.StringMaterialization.Segments[0]
				if err := Verify(module); err == nil || !strings.Contains(err.Error(), "repeat-count") {
					t.Fatalf("a leading repeat-count was accepted: %v", err)
				}
				op.StringMaterialization.Segments[0], op.StringMaterialization.Segments[1] = op.StringMaterialization.Segments[1], op.StringMaterialization.Segments[0]
			}
		}
	}
	if found != 1 {
		t.Fatalf("materializations = %d, want 1 (a zero count needs none)", found)
	}
}
