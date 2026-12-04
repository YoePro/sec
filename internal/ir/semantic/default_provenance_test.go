package semantic

import (
	"math/big"
	"strings"
	"testing"
)

// The canonical empty owner carries no backing, allocation identity or
// count, and no operation without operands may produce a safe slice except
// a call result or a storage load whose provenance is checked where the value
// was produced (default_values.md §§ 29–30).
//
// Rules:
//   - rules/types/default_values.md — §§ 29(1)–(2), 30(2)–(4)
//   - rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 7, 22
func TestDefaultProvenanceVerifier(t *testing.T) {
	owners, err := hostedModule(t, `module main

fn Empty() uint {
    let mut values: int[]
    return values.Len
}

fn main() int {
    return 0
}
`, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(owners); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Operation){
		"backing": func(op *Operation) {
			op.Backing = &BackingMetadata{Domain: 1, Transition: "establish-domain", Allocation: 1, Context: 1}
		},
		"count":      func(op *Operation) { op.Integer = big.NewInt(4) },
		"allocation": func(op *Operation) { op.Backing = &BackingMetadata{Allocation: 7} },
	} {
		module, err := hostedModule(t, `module main

fn Empty() uint {
    let mut values: int[]
    return values.Len
}

fn main() int {
    return 0
}
`, 18)
		if err != nil {
			t.Fatal(err)
		}
		mutated := false
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if block.Operations[index].Kind == OpDynamicArrayEmpty {
						mutate(&block.Operations[index])
						mutated = true
					}
				}
			}
		}
		if !mutated {
			t.Fatal("no dynamic-array.empty")
		}
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), "canonical empty owner") {
			t.Errorf("%s: verify = %v", name, err)
		}
	}

	// A slice from nothing: relabel an operand-free result as a slice.
	slices, err := analyzedModule(t, `module main

fn Head(values: ref int[]) int {
    return values[0]
}
`, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(slices); err != nil {
		t.Fatal(err)
	}
	var sliceType TypeID
	for _, fn := range slices.Functions {
		for _, parameter := range fn.Parameters {
			if typeHasKind(slices.Types, parameter.Value.Type, TypeSharedSlice) {
				sliceType = parameter.Value.Type
			}
		}
	}
	if sliceType == 0 {
		t.Fatal("no shared slice parameter")
	}
	for _, kind := range []OpKind{OpConstInt, OpArrayDefault, OpStructConstruct} {
		op := Operation{Kind: kind, Results: []Value{{ID: 99, Type: sliceType}}}
		if err := verifySliceProvenance(slices.Types, op); err == nil || !strings.Contains(err.Error(), "without an origin") {
			t.Errorf("%s fabricating a slice: %v", kind, err)
		}
	}
	for _, kind := range []OpKind{OpDirectCall, OpStorageLoad, OpStaticLoad} {
		op := Operation{Kind: kind, Results: []Value{{ID: 99, Type: sliceType}}}
		if err := verifySliceProvenance(slices.Types, op); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}
