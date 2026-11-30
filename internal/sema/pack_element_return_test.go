package sema

import (
	"strings"
	"testing"
)

// MD-123 (alternative A, existing rules confirmed): returning values[0] of a
// heterogeneous reference pack as `ref int` is rejected at the generic
// declaration, with or without a call whose first argument is ref int; the
// help explains that the generic contract does not establish the element
// type and suggests an explicitly typed leading parameter (§§ 1(3)-(4),
// 4(1), 4(4)).
// Rules: rules/declarations/functions.md — §§ 12, 38A(8); rules/compiler/monomorphization.md — § 5.
func TestPackElementReturnNeedsDeclaredType(t *testing.T) {
	declaration := "module main\n\nfn First[...T](values: ...ref T) ref int {\n    return values[0]\n}\n\n"
	for name, body := range map[string]string{
		"no call":  "fn main() int {\n    return 0\n}\n",
		"int call": "fn main() int {\n    let x := 1\n    let r := First(ref x)\n    return *r\n}\n",
	} {
		errors := analyzeSourceRaw(t, declaration+body)
		if len(errors) != 1 || errors[0].Line != 4 || !strings.Contains(errors[0].Message, "function First must return ref int") ||
			!strings.Contains(errors[0].Help, "does not establish ref int for this pack element") || !strings.Contains(errors[0].Help, "explicitly typed leading parameter") {
			t.Fatalf("%s: want one declaration-site return error with the pack help, got %+v", name, errors)
		}
	}
}

// The existing ways to express the intent stay valid: a leading generic
// parameter with an empty or heterogeneous trailing pack, and a concrete
// ref int leading parameter that ordinary call typing checks (§§ 2(1)-(2),
// 4(2)).
// Rules: rules/declarations/functions.md — § 38A; rules/declarations/generics.md — § 16A.
func TestPackLeadingParameterReturnForms(t *testing.T) {
	valid := `module main

fn First[T, ...R](first: ref T, rest: ...ref R) ref T {
    return first
}

fn FirstInt[...R](first: ref int, rest: ...ref R) ref int {
    return first
}

fn main() int {
    let x := 1
    let flag := true
    let alone := First(ref x)
    let mixed := First(ref x, ref flag, ref x)
    let concrete := FirstInt(ref x, ref flag)
    return *alone + *mixed + *concrete
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("leading-parameter forms rejected: %v", errors)
	}
	errors := analyzeSourceRaw(t, "module main\n\nfn FirstInt[...R](first: ref int, rest: ...ref R) ref int {\n    return first\n}\n\nfn main() int {\n    let flag := true\n    let r := FirstInt(ref flag)\n    return *r\n}\n")
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "argument 1 to FirstInt must be ref int, got ref bool") {
		t.Fatalf("incompatible first argument must fail ordinary call typing: %v", errors)
	}
}
