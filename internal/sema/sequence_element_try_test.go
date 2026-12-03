package sema

import (
	"strings"
	"testing"
)

const sequenceElementTryPrelude = `module main

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Sink(-> t: Token) void {
    discard t
}

type OtherError enum error {
    Failed,
}

`

// MD-124: try on a writable sequence element replacement is a fallible
// assignment with IndexError for fixed arrays, dynamic arrays, slices and
// lists; it propagates or is handled locally, the ordinary write stays the
// panicking form, a `<-` source stays available on the failure edge (the
// replacement was never evaluated), and the converted check adds no bounds
// panic effect, so @noPanic holds (MD124-01..05, 15, 22, 24, 30, 33, 35, 41).
//
// Rules:
//   - rules/collections/collections.md — §§ 8.3–8.4
//   - rules/errors/runtime_checks.md — § 24(4)
//   - rules/errors/errorhandling.md — § 23
func TestSequenceElementTryAssignment(t *testing.T) {
	valid := sequenceElementTryPrelude + `fn Fixed(index: int) Result[void, IndexError] {
    let mut values: int[4] := [1, 2, 3, 4]
    try values[index] = 9
    discard values
    return Ok()
}

fn Dynamic(index: int, values: ref mut int[]) Result[void, IndexError] {
    try values[index] = 3
    return Ok()
}

fn Listed(index: int, values: ref mut list[int]) void {
    try values[index] = 2 {
        Err(IndexError.OutOfBounds) => {
        }
    }
}

fn Ordinary(index: int, values: ref mut int[]) void {
    values[index] = 1
}

fn Owned(index: int, resources: ref mut Token[]) void {
    let resource := Token { id: 1 }
    try resources[index] <- resource {
        Err(IndexError.OutOfBounds) => {
            Sink(<-resource)
        }
    }
}

@noPanic
fn Guaranteed(index: int, values: ref mut int[]) Result[void, IndexError] {
    try values[index] = 5
    return Ok()
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("valid fallible element replacements rejected: %v", errors)
	}
	for name, check := range map[string]struct{ body, want string }{
		"incompatible channel": {"fn F(index: int, values: ref mut int[]) Result[void, OtherError] {\n    try values[index] = 1\n    return Ok()\n}\n", "naked try assignment propagates IndexError with return Err, but this function returns Result[void, OtherError]"},
		"static invalid index": {"fn F() Result[void, IndexError] {\n    let mut values: int[4] := [1, 2, 3, 4]\n    try values[7] = 1\n    discard values\n    return Ok()\n}\n", "array index 7 is out of bounds for int[4]"},
		"success handler":      {"fn F(index: int, values: ref mut int[]) void {\n    try values[index] = 1 {\n        Ok(_) => {\n        }\n    }\n}\n", "Ok(...) is a success handler and is not allowed in try"},
		"moved on success":     {"fn F(index: int, resources: ref mut Token[]) Result[void, IndexError] {\n    let resource := Token { id: 1 }\n    try resources[index] <- resource\n    Sink(<-resource)\n    return Ok()\n}\n", "use of moved value resource"},
		"ordinary noPanic":     {"@noPanic\nfn F(index: int, values: ref mut int[]) void {\n    values[index] = 1\n}\n", "does not satisfy @noPanic: reachable may-panic-bounds effect"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, sequenceElementTryPrelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}

// Compound indexed assignment keeps its own rules: MD-124 covers only `=` and
// `<-`, so `try values[index] += 1` is not a fallible element replacement
// (MD-124 § 8(2)).
// Rules: rules/collections/collections.md — § 8.4.
func TestSequenceElementTryCompoundExcluded(t *testing.T) {
	source := sequenceElementTryPrelude + "fn F(index: int, values: ref mut int[]) Result[void, IndexError] {\n    try values[index] += 1\n    return Ok()\n}\n\nfn main() int {\n    return 0\n}\n"
	joined := ""
	for _, err := range analyzeSourceRaw(t, source) {
		joined += err.Error() + "\n"
	}
	if !strings.Contains(joined, "try assignment requires a fallible assignment target") {
		t.Fatalf("compound indexed try accepted:\n%s", joined)
	}
}

// Every index of the destination path converts (owner decision 2026-12-03):
// `try grid[i][j] = v` adds no bounds panic effect for grid[i] either, so
// @noPanic holds, while the ordinary nested write still fails it.
// Rules: rules/collections/collections.md — § 8.3.
func TestSequenceElementTryNestedPath(t *testing.T) {
	valid := sequenceElementTryPrelude + "@noPanic\nfn F(i: int, j: int) Result[void, IndexError] {\n    let mut grid: int[2][2] := [[1, 2], [3, 4]]\n    try grid[i][j] = 9\n    discard grid\n    return Ok()\n}\n\nfn main() int {\n    return 0\n}\n"
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("nested fallible write rejected: %v", errors)
	}
	ordinary := sequenceElementTryPrelude + "@noPanic\nfn F(i: int, j: int) void {\n    let mut grid: int[2][2] := [[1, 2], [3, 4]]\n    grid[i][j] = 9\n    discard grid\n}\n\nfn main() int {\n    return 0\n}\n"
	joined := ""
	for _, err := range analyzeSourceRaw(t, ordinary) {
		joined += err.Error() + "\n"
	}
	if !strings.Contains(joined, "may-panic-bounds") {
		t.Fatalf("ordinary nested write satisfied @noPanic:\n%s", joined)
	}
}
