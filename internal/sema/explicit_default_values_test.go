package sema

import (
	"strings"
	"testing"
)

const explicitDefaultPrelude = `module main
enum Color { Red, Blue }
enum Unit string { Metre = "m", Second = "s" }
type Point struct { X: int, Y: int }
type Figure union { Circle(int), Box { W: int, H: int }, Nothing }
type Percent int range 1..100
fn Eight() int { return 8 }
fn Text() string { return "ab" }
fn Corner() Point { return Point { X: 2, Y: 9 } }
fn Six() Result[int, ConversionError] { return Ok(6) }
DECLARATION
fn main() int {
    let mut value: Mine
    discard value
    return 0
}
`

// TestExplicitDefaultsAcceptEveryCompileTimeValue resolves defaults of each
// expression form and value kind, and checks the resolved value itself.
// Rules: rules/types/default_values.md — §§ 7(3)-(4), 28-34;
// rules/types/contracts.md — § 11.
func TestExplicitDefaultsAcceptEveryCompileTimeValue(t *testing.T) {
	for name, test := range map[string]struct{ declaration, want string }{
		"call":              {"type Mine int default Eight()", "8"},
		"text call":         {"type Mine string default Text()", `"ab"`},
		"index":             {"type Mine int default [4, 5, 6][1]", "5"},
		"field":             {"type Mine int default Corner().Y", "9"},
		"try":               {"type Mine int default (try Six() { Err(_) => 1 })", "6"},
		"match":             {"type Mine int default match Color.Blue {\n Color.Red => 1\n Color.Blue => 3\n}", "3"},
		"enum to integer":   {"type Mine int default int(Color.Blue)", "1"},
		"array":             {"type Mine int[3] default [1, 2, 4]", "[1, 2, 4]"},
		"unique array":      {"type Mine int[2] unique default [1, 2]", "[1, 2]"},
		"constrained items": {"type Mine Percent[2] default [50, 60]", "[50, 60]"},
		"nested array":      {"type Mine int[2][2] default [[1, 2], [3, 4]]", "[[1, 2], [3, 4]]"},
		"struct":            {"type Mine Point default Point { X: 1, Y: 2 }", "Mine { X: 1, Y: 2 }"},
		"struct call":       {"type Mine Point default Corner()", "Mine { X: 2, Y: 9 }"},
		"union payload":     {"type Mine Figure default Figure.Circle(7)", "Mine.Circle(7)"},
		"union fields":      {"type Mine Figure default Figure.Box { W: 3, H: 4 }", "Mine.Box { W: 3, H: 4 }"},
		"empty owner":       {"type Mine int[] default []", "[]"},
	} {
		t.Run(name, func(t *testing.T) {
			analyzer, errors := analyzeSourceWithAnalyzerRaw(t, strings.Replace(explicitDefaultPrelude, "DECLARATION", test.declaration, 1))
			if len(errors) != 0 {
				t.Fatal(errors)
			}
			typ := analyzer.types["Mine"]
			if got := defaultResolutionDisplay(typ, DefaultValueOf(typ)); got != test.want {
				t.Fatalf("default %s, want %s", got, test.want)
			}
		})
	}
}

// TestExplicitDefaultRejections reports the source error of a default that is
// no value of its type, once and at the default.
// Rules: rules/types/default_values.md — §§ 7(4), 9, 49, 52;
// rules/types/contracts.md — § 11(3).
func TestExplicitDefaultRejections(t *testing.T) {
	for name, test := range map[string]struct{ declaration, want string }{
		"repeated element":     {"type Mine int[3] unique default [1, 2, 1]", "is invalid for Mine"},
		"short array":          {"type Mine int[3] default [1, 2]", "2 elements, expected 3"},
		"element contract":     {"type Mine Percent[2] default [50, 160]", "violates range"},
		"allocating array":     {"type Mine int[] default [1, 2]", "nonempty array literal"},
		"empty for notEmpty":   {"type Mine int[] notEmpty default []", "is invalid for Mine"},
		"enum for struct":      {"type Mine Point default Color.Red", "not representable by Mine"},
		"struct for other":     {"type Other struct { X: int, Y: int }\ntype Mine Other default Corner()", "not representable by Mine"},
		"array for scalar":     {"type Mine int default [1, 2]", "not representable by Mine"},
		"index outside":        {"type Mine int default [1, 2][5]", "out of bounds"},
		"unknown function":     {"type Mine int default Undefined()", "unknown function or type Undefined"},
		"unknown struct field": {"type Mine Point default Point { X: 1, Z: 2 }", "Z"},
	} {
		t.Run(name, func(t *testing.T) {
			source := strings.Replace(explicitDefaultPrelude, "DECLARATION", test.declaration, 1)
			source = strings.Replace(source, "    let mut value: Mine\n    discard value\n", "", 1)
			errors := analyzeSourceRaw(t, source)
			if len(errors) != 1 || !strings.Contains(errors[0].Message, test.want) {
				t.Fatalf("got %v, want one error with %q", errors, test.want)
			}
		})
	}
}

// TestDefaultFromFunctionIsTheVariablesValue proves that a default known only
// after execution, not the type's zero, is the value flow analysis uses.
// Rules: rules/types/default_values.md — §§ 7(4), 41, 50;
// rules/compiler/compile_time_evaluation.md — § 51.
func TestDefaultFromFunctionIsTheVariablesValue(t *testing.T) {
	source := `module main
fn Eight() int { return 8 }
type Mine int default Eight()
fn main() int {
    let items := [1, 2, 3]
    let mut at: Mine
    return items[int(at)]
}
`
	errors := analyzeSourceRaw(t, source)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "index 8 is out of bounds") {
		t.Fatalf("got %v, want index 8 out of bounds", errors)
	}
}
