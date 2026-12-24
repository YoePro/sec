package semantic

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Before slices lower, a homogeneous pack cannot become a scalar call whose
// validity accidentally depends on supplying exactly one variadic argument.
// Rules: rules/declarations/functions.md §§28–29;
// rules/compiler/semantic_ir.md §27A; rules/platform/ffi.md §26.
func TestHomogeneousVariadicCallBoundary(t *testing.T) {
	for _, arguments := range []string{"", "1", "1, 2"} {
		t.Run(arguments, func(t *testing.T) {
			source := fmt.Sprintf("module main\nfn Pick(values: ...int) int { return 7 }\nfn main() int { return Pick(%s) }\n", arguments)
			_, err := analyzedModule(t, source, 15)
			var unsupported *UnsupportedFeatureError
			if !errors.As(err, &unsupported) || unsupported.Feature != "homogeneous native variadic pack call" || unsupported.Location.Line != 3 {
				t.Fatalf("expected source-located native pack boundary, got %v", err)
			}
		})
	}
}

// An unsupported variadic sibling must not block a Sema-selected fixed call;
// the declaration keys still distinguish the ordinary and native-pack shapes.
// Rules: rules/declarations/functions.md §§19–20,28–29;
// rules/compiler/semantic_ir.md §61; rules/platform/ffi.md §26.
func TestHomogeneousVariadicFixedPreference(t *testing.T) {
	module, err := analyzedModule(t, `module main
fn Pick(value: int) int { discard value return 11 }
fn Pick(values: ...int) int { return 22 }
fn main() int { return Pick(1) }
`, 17)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, id := range []FunctionID{"main::Pick(int)", "main::Pick(...int)"} {
		found := false
		for _, function := range module.Functions {
			if function.ID == id {
				found = !function.Extern && function.ABI != "C"
			}
		}
		if !found {
			t.Fatalf("lost native declaration identity %s", id)
		}
	}
	text := Format(module)
	if !strings.Contains(text, `call.direct "main::Pick(int)"`) || strings.Contains(text, `call.direct "main::Pick(...int)"`) {
		t.Fatal(text)
	}
}

// A homogeneous pack is one shared slice of a frame-local array: one operand
// whatever the argument count, and the callee reads its length from the view.
// Rules: rules/declarations/functions.md §§28–29,35; rules/compiler/semantic_ir.md §27A.
func TestHomogeneousPackIsOneSharedView(t *testing.T) {
	for count, arguments := range []string{"", "1", "1, 2"} {
		module, err := analyzedModule(t, fmt.Sprintf("module main\nfn Pick(values: ...int) uint { return values.Len }\nfn main() int { if Pick(%s) == 0 { return 1 }\nreturn 0 }\n", arguments), 17)
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(module); err != nil {
			t.Fatal(err)
		}
		calls := 0
		for _, function := range module.Functions {
			if function.ID == "main::Pick(...int)" {
				if typ, _ := module.Types.Lookup(function.Parameters[0].Value.Type); len(function.Parameters) != 1 || typ.Kind != TypeSharedSlice {
					t.Fatalf("pack parameter is %+v", typ)
				}
			}
			for _, block := range function.Blocks {
				for _, op := range block.Operations {
					switch op.Kind {
					case OpArrayConstruct:
						if op.ArrayLength != fmt.Sprint(count) {
							t.Errorf("pack of %d arguments has storage for %s", count, op.ArrayLength)
						}
					case OpDirectCall:
						calls++
						if len(op.Operands) != 1 || op.ArgumentActions[0] != ArgumentSharedReference {
							t.Errorf("pack call operands: %v %v", op.Operands, op.ArgumentActions)
						}
					}
				}
			}
		}
		if calls != 1 {
			t.Fatalf("%d calls", calls)
		}
	}
}

// A spread whose length is known only at run time beside other arguments of
// its pack, and a consuming spread of owned elements, are named boundaries.
// Rules: rules/declarations/spread.md §§4.1,4.4; rules/declarations/functions.md §35.
func TestHomogeneousPackNamedBoundaries(t *testing.T) {
	for source, feature := range map[string]string{
		"fn Sum(values: ...int) int { return values[0] }\nfn Two(values: ...int) int { return Sum(1, values...) }\nfn main() int { return Two(1) }\n":                                                           "runtime-length spread beside other arguments of the same pack",
		"type H struct { id: int }\nimpl H { free { } }\nfn Eat(values: ...H) int { return values[0].id }\nfn Pass(values: ...H) int { return Eat(<-values...) }\nfn main() int { return Pass(H { id: 1 }) }\n": "consuming spread of a pack with owned elements",
	} {
		_, err := analyzedModule(t, "module main\n"+source, 17)
		var unsupported *UnsupportedFeatureError
		if !errors.As(err, &unsupported) || unsupported.Feature != feature || unsupported.Location.Line == 0 {
			t.Errorf("want boundary %q, got %v", feature, err)
		}
	}
}

// A forced-consuming parameter stays distinct from an ordinary by-value one
// in Semantic IR also when its type is trivially copied.
// Rules: rules/declarations/functions.md §§9–10,18; rules/compiler/semantic_ir.md §27A.
func TestForcedConsumingParameterMode(t *testing.T) {
	module, err := analyzedModule(t, `module main
fn Eat(-> n: int) int { return n }
fn Read(n: int) int { return n }
fn main() int { let n := 2
return Eat(<-n) - Read(2) }
fn Look(n: ref int) int { return *n }
`, 17)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range module.Functions {
		for index := range function.Parameters {
			if want := function.Name == "Eat"; function.Parameters[index].Consuming != want {
				t.Errorf("%s consuming = %t", function.Name, !want)
			}
		}
	}
	if text := Format(module); strings.Count(text, " consuming") != 1 {
		t.Error(text)
	}
	for _, function := range module.Functions {
		if function.Name == "Look" {
			function.Parameters[0].Consuming = true
		}
	}
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "consuming parameter n") {
		t.Errorf("consuming borrow accepted: %v", err)
	}
}
