package semantic

import (
	"os"
	"strings"
	"testing"
)

// `.Ptr` of a dynamic array, a slice and their elements is one address
// operation each; an element keeps its bounds check.
// Rules: rules/collections/collections.md — § 3.3;
// rules/memory/raw_pointers.md — § 17(7)-(9).
func TestSequencePointers(t *testing.T) {
	module := callABIModuleOf(t, `module main

type Point struct { X: int32, Y: int32, }

fn Owned(values: ref mut list[Point]) RawPtr[Point] { unsafe { return values.Ptr } }
fn Borrowed(values: ref byte[]) RawPtr[byte] { unsafe { return values.Ptr } }
fn Field(points: ref Point[], index: uint) RawPtr[int32] { unsafe { return points[index].Y.Ptr } }
`, "amd64")
	text := Format(module)
	for _, want := range []string{"dynamic-array.data-ptr", "slice.data-ptr", "slice.index-in-bounds", "raw-pointer.from-place", "raw-pointer.field"} {
		if !strings.Contains(text, want) {
			t.Errorf("printed module lacks %q:\n%s", want, text)
		}
	}
	pointer := func(kind TypeKind) TypeID {
		return module.Types.Intern(Type{Kind: TypeRawPointer, Element: module.Types.Intern(Type{Kind: kind, Name: "bool"})})
	}
	broken := 0
	for _, function := range module.Functions {
		for _, block := range function.Blocks {
			for index := range block.Operations {
				op := &block.Operations[index]
				if op.Kind != OpDynamicArrayDataPointer && op.Kind != OpSliceDataPointer {
					continue
				}
				saved := op.Results[0].Type
				op.Results[0].Type = pointer(TypeBool)
				if err := Verify(module); err == nil || !strings.Contains(err.Error(), "element") {
					t.Errorf("%s with another pointee verifies: %v", op.Kind, err)
				}
				op.Results[0].Type = saved
				broken++
			}
		}
	}
	if broken != 2 {
		t.Errorf("found %d address operations", broken)
	}
	if err := Verify(module); err != nil {
		t.Error(err)
	}
}

// A slice of a fixed array in local storage has the same address operation.
// Rules: rules/collections/collections.md — § 3.3.
func TestLocalSlicePointer(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/semantic_ir/package16_boundaries/pointer.sec")
	if err != nil {
		t.Fatal(err)
	}
	if text := Format(callABIModuleOf(t, string(source), "amd64")); !strings.Contains(text, "slice.data-ptr") {
		t.Errorf("no address operation:\n%s", text)
	}
}
