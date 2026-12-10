package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A verified @noPanic or @noAlloc covers every body the function reaches,
// not only its own statements: defer bodies, destructors of its locals,
// lambdas it calls and generic specializations each carry the violation
// with the path through them (attributes.md §§ 58(1), 61(1)-(2)).
// Rules: rules/foundations/attributes.md — §§ 58, 61; rules/analysis/effect_analysis.md — "Transitive effects".
func TestVerifiedGuaranteesCoverDeferDestructorLambdaAndGenericPaths(t *testing.T) {
	source := `
type Guard struct {
	code: int
}

impl Guard {
	free {
		discard Joined("free", "body")
		panic "boom"
	}
}

fn Joined(left: string, right: string) Result[string, StringError] {
	let joined := try left + right
	return Ok(joined)
}

fn Boom[T](value: T) T {
	discard Joined("generic", "body")
	panic "generic"
}

@noPanic
@noAlloc
fn DeferPath() void {
	defer {
		discard Joined("defer", "body")
		panic "late"
	}
}

@noPanic
@noAlloc
fn DestructorPath() void {
	let guard := Guard{code: 1}
	discard guard
}

@noPanic
@noAlloc
fn LambdaPath() void {
	let run := fn() void {
		discard Joined("lambda", "body")
		panic "lambda"
	}
	run()
}

@noPanic
@noAlloc
fn GenericPath() int {
	return Boom[int](1)
}
`
	errors := analyzeSourceRaw(t, source)
	// The allocation path names a destructor @free:Guard, the panic path
	// Guard.free; both identify the same body.
	want := map[string][]string{
		"DeferPath":      {"-> defer"},
		"DestructorPath": {"-> Guard.free", "-> @free:Guard"},
		"LambdaPath":     {"-> lambda"},
		"GenericPath":    {"-> Boom"},
	}
	panics, allocations := map[string]bool{}, map[string]bool{}
	for _, err := range errors {
		for name, paths := range want {
			if !strings.HasPrefix(err.Message, "function "+name+" does not satisfy") {
				continue
			}
			found := false
			for _, path := range paths {
				found = found || strings.Contains(err.Message, path)
			}
			if !found {
				t.Errorf("%s: path missing %q: %s", name, paths, err.Message)
			}
			switch err.ID {
			case diagnostics.NoPanicViolation:
				panics[name] = true
			case diagnostics.NoAllocViolation:
				allocations[name] = true
			}
		}
	}
	for name := range want {
		if !panics[name] || !allocations[name] {
			t.Errorf("%s: @noPanic violation %t, @noAlloc violation %t, want both: %v", name, panics[name], allocations[name], errors)
		}
	}
}
