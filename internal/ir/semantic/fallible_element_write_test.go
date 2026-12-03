package semantic

import (
	"strings"
	"testing"
)

const fallibleElementWriteSource = `module main

fn Propagate(index: int) Result[int, IndexError] {
    let mut values: int[4] := [1, 2, 3, 4]
    try values[index] = 9
    return Ok(values[0])
}

fn Recovered(index: int) int {
    let mut values: int[4] := [1, 2, 3, 4]
    try values[index] = 9 {
        Err(_) => {
            values[0] = 7
        }
    }
    return values[0]
}
`

// MD-124: a fallible fixed-array element replacement lowers through the
// ordinary guarded write whose out-of-bounds edge is the typed IndexError
// failure: the failure edge materializes IndexError.OutOfBounds and
// propagates or enters the local handlers without evaluating the
// replacement, replacing the element or storing; the guard dominates the
// replacement; a handled write rejoins the handlers; writable slices and
// owning dynamic arrays form their guarded element Place only on the success
// edge, the failure edge running the propagation cleanup; every index of a
// nested fixed-array path shares the typed edge; and a moved owned element
// lowers (lists have no Semantic IR type yet) (MD124-01..03, 33, 35, 45, 46, 49).
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 126.17
//   - rules/collections/collections.md — §§ 8.3–8.4
func TestFallibleElementWrite(t *testing.T) {
	module, err := analyzedModule(t, fallibleElementWriteSource, 17)
	if err != nil {
		t.Fatalf("fallible fixed-array write did not lower: %v", err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v", err)
	}
	for _, fn := range module.Functions {
		var failure, guarded *Block
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpEnumConstant {
					failure = block
				}
				if op.Kind == OpArrayReplace && op.ArrayCheckKind == ArrayIndexRuntimeCheck {
					guarded = block
				}
			}
		}
		if failure == nil || guarded == nil {
			t.Fatalf("%s: missing typed failure edge or guarded replacement:\n%s", fn.Name, Format(module))
		}
		for _, op := range failure.Operations {
			if op.Kind == OpArrayReplace && op.ArrayCheckKind == ArrayIndexRuntimeCheck || op.Kind == OpBoundsFailure || op.Kind == OpConstInt && op.Integer != nil && op.Integer.Int64() == 9 {
				t.Fatalf("%s: failure edge evaluates the replacement or panics:\n%s", fn.Name, Format(module))
			}
		}
		for _, op := range guarded.Operations {
			if op.Kind == OpBoundsFailure {
				t.Fatalf("%s: fallible write still reaches the bounds panic", fn.Name)
			}
		}
	}
	printed := Format(module)
	if !strings.Contains(printed, "[handler=err-catch-all") || !strings.Contains(printed, "[handler=ok") {
		t.Fatalf("handled write does not join its handlers:\n%s", printed)
	}

	// Slices and owning dynamic arrays form the guarded element Place only on
	// the success edge; the failure edge runs the propagation cleanup.
	sequences, err := analyzedModule(t, `module main

fn Slice(index: int, values: ref mut int[]) Result[void, IndexError] {
    try values[index] = 3
    return Ok()
}

fn Owning(index: int) Result[uint, IndexError] {
    let mut d: int[] := []
    try d[index] = 3
    return Ok(d.Len)
}
`, 18)
	if err != nil {
		t.Fatalf("slice and dynamic-array fallible writes did not lower: %v", err)
	}
	if err := Verify(sequences); err != nil {
		t.Fatalf("verify: %v", err)
	}
	for _, fn := range sequences.Functions {
		for _, block := range fn.Blocks {
			hasError, hasPlace := false, false
			for _, op := range block.Operations {
				hasError = hasError || op.Kind == OpEnumConstant
				hasPlace = hasPlace || op.Kind == OpSliceElementPlace || op.Kind == OpDynamicArrayElementPlace || op.Kind == OpPlaceWrite || op.Kind == OpBoundsFailure
			}
			if hasError && hasPlace {
				t.Fatalf("%s: failure edge forms or writes the element Place:\n%s", fn.Name, Format(sequences))
			}
		}
	}
	if printed := Format(sequences); !strings.Contains(printed, "cleanup.run-function exit=error-propagation") || strings.Count(printed, "place.write") != 2 {
		t.Fatalf("owning dynamic array is not cleaned on the failure edge or a write is missing:\n%s", printed)
	}

	// Every index of a nested destination path takes the typed edge
	// (owner decision 2026-12-03): both failure points materialize
	// IndexError.OutOfBounds and share one failure handling, and the
	// replacement is evaluated only after both checks.
	nested, err := analyzedModule(t, `module main

fn Nested(i: int, j: int) Result[int, IndexError] {
    let mut grid: int[2][2] := [[1, 2], [3, 4]]
    try grid[i][j] = 9
    return Ok(grid[0][0])
}
`, 17)
	if err != nil {
		t.Fatalf("nested fallible write did not lower: %v", err)
	}
	if err := Verify(nested); err != nil {
		t.Fatalf("verify: %v", err)
	}
	printed = Format(nested)
	if strings.Count(printed, "enum.constant") != 2 || strings.Count(printed, "result.err") != 1 || strings.Contains(printed, "fail.bounds") {
		t.Fatalf("nested failure points do not share one typed failure edge:\n%s", printed)
	}

	// A moved owned source is consumed only on the success edge
	// (TestOwnedElementReplacement covers the owned forms in full).
	moved, err := analyzedModule(t, `module main

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Moved(index: int, resource: Token) Result[void, IndexError] {
    let mut slots: Token[2] := [Token { id: 1 }, Token { id: 2 }]
    try slots[index] <- resource
    discard slots
    return Ok()
}
`, 17)
	if err != nil {
		t.Fatalf("moved fallible write did not lower: %v", err)
	}
	if err := Verify(moved); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

// The verifier rejects an unchecked index on a lowered fallible element
// replacement: a guarded replacement or element Place without its guard,
// a runtime index relabelled with a constant proof, and a constant proof
// whose index lies outside the array (MD124-47).
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 126.17
func TestFallibleElementWriteVerifier(t *testing.T) {
	source := `module main

fn Fixed(index: int) Result[int, IndexError] {
    let mut values: int[4] := [1, 2, 3, 4]
    try values[index] = 9
    return Ok(values[0])
}

fn Slice(index: int, values: ref mut int[]) Result[void, IndexError] {
    try values[index] = 3
    return Ok()
}
`
	for name, check := range map[string]struct {
		mutate func(module *Module, op *Operation) bool
		want   string
	}{
		"unguarded replacement": {func(module *Module, op *Operation) bool {
			if op.Kind != OpArrayReplace || op.ArrayCheckKind != ArrayIndexRuntimeCheck {
				return false
			}
			op.ArrayGuard = 0
			return true
		}, "invalid runtime bounds provenance"},
		"fabricated constant proof": {func(module *Module, op *Operation) bool {
			if op.Kind != OpArrayReplace || op.ArrayCheckKind != ArrayIndexRuntimeCheck {
				return false
			}
			op.ArrayCheckKind, op.ArrayProofKind, op.ArrayGuard = ArrayIndexProvenSafe, ArrayIndexProofConstant, 0
			return true
		}, "constant bounds proof for a non-constant index"},
		"constant outside the array": {func(module *Module, op *Operation) bool {
			if op.Kind != OpConstInt || op.Integer == nil || op.Integer.Int64() != 0 || op.Location.Line != 6 {
				return false
			}
			op.Integer.SetInt64(4)
			return true
		}, "outside 0..4"},
		"unguarded slice place": {func(module *Module, op *Operation) bool {
			if op.Kind != OpSliceElementPlace {
				return false
			}
			op.ArrayGuard = 0
			return true
		}, "invalid runtime bounds provenance"},
	} {
		t.Run(name, func(t *testing.T) {
			module, err := analyzedModule(t, source, 18)
			if err != nil {
				t.Fatal(err)
			}
			mutated := false
			for _, fn := range module.Functions {
				for _, block := range fn.Blocks {
					for index := range block.Operations {
						if !mutated && check.mutate(module, &block.Operations[index]) {
							mutated = true
						}
					}
				}
			}
			if !mutated {
				t.Fatal("no operation to mutate")
			}
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), check.want) {
				t.Fatalf("verify = %v, want %q", err, check.want)
			}
		})
	}
}
