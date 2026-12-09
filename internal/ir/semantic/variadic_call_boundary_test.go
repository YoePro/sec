package semantic

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Unsupported homogeneous packs cannot become scalar calls whose validity
// accidentally depends on supplying exactly one variadic argument.
// Rules: rules/declarations/functions.md §§28–29;
// rules/compiler/semantic_ir.md §27A; rules/platform/ffi.md §26.
func TestHomogeneousVariadicCallBoundary(t *testing.T) {
	for _, arguments := range []string{"", "1", "1, 2"} {
		t.Run(arguments, func(t *testing.T) {
			source := fmt.Sprintf("module main\nfn Pick(values: ...int) int { return 7 }\nfn main() int { return Pick(%s) }\n", arguments)
			_, err := analyzedModule(t, source, 17)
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
