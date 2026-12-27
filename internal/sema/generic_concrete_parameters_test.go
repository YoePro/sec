package sema

import (
	"strings"
	"testing"
)

// Only generic parameters are inferred. An argument of a concrete parameter
// is checked by the instantiated call, so a literal takes that type.
// Rules: rules/declarations/generics.md — "Generic argument inference";
// rules/declarations/functions.md — § 38A(4).
func TestGenericCallChecksConcreteParametersAfterInference(t *testing.T) {
	const declarations = "module main\nfn Keep[T](value: T, name: int8) T {\n    discard name\n    return value\n}\nfn Use() void {\n    "
	for _, test := range []struct{ call, want string }{
		{"discard Keep(5, 3)", ""},
		{"discard Keep[bool](true, 3)", ""},
		{"discard Keep(5, 300)", "value 300 overflows int8"},
		{"discard Keep(5, \"x\")", "argument 2 to Keep must be int8, got string"},
		{"discard Keep[int](5, true)", "argument 2 to Keep must be int8, got bool"},
	} {
		errors := NewAnalyzer().Analyze(parseTestingRunProgram(t, declarations+test.call+"\n}\n"))
		if test.want == "" {
			if len(errors) != 0 {
				t.Errorf("%s: %v", test.call, errors)
			}
			continue
		}
		if len(errors) != 1 || !strings.Contains(errors[0].Error(), test.want) {
			t.Errorf("%s: errors = %v, want %q", test.call, errors, test.want)
		}
	}
}

// The compiler-known Scale setter ends no owned value, so it leaves the
// allocation and panic behavior of its caller known.
// Rules: rules/memory/destruction.md — § 13; rules/library/core-library.md — § 10.1.
func TestDecimalScaleSetterHasNoDestructionEffect(t *testing.T) {
	source := "module main\n@noAlloc\nfn Set(value: decimal, scale: int32) Result[decimal, PrecisionError] {\n    let mut result := value\n    try result.Scale = scale\n    return Ok(result)\n}\n"
	if errors := NewAnalyzer().Analyze(parseTestingRunProgram(t, source)); len(errors) != 0 {
		t.Fatal(errors)
	}
}
