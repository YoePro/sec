package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Hover over a reference holder's declaration shows the returned-reference
// source, the Arena generation it depends on with the invalidating Reset,
// and the end of the retained borrow, from Sema facts only.
// Rules: rules/memory/lifetime_analysis.md — §§ 2, 6, 12; rules/memory/arena.md — § 44;
// rules/tooling/lsp.md — "Hover".
func TestLifetimeHover(t *testing.T) {
	text := `module main

type Pair struct {
    a: int,
    b: int,
}

fn First(pair: ref Pair) ref int {
    return ref pair.a
}

fn Main() int {
    let pair := Pair { a: 1, b: 2 }
    let first := First(ref pair)
    let copy := *first
    let other := 3
    return copy + other
}

fn Scratch() Result[int, AllocationError] {
    let mut arena := try Arena.WithCapacity(64u)
    let slot := try arena.New[int]()
    *slot = 4
    let value := *slot
    arena.Reset()
    return Ok(value)
}
`
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	cases := []struct {
		marker string
		want   []string
	}{
		{"first := First", []string{"**Lifetime**", "returned reference: `First` returns a reference into `pair.a`", "retained by: `first`; the dependency ends after its last required use, before 16:5", "guarantee: every accepted use reaches the live referent; proven at compile time", "representation: one address", "reference: shared (`ref`)", "bounds: one value", "invalidation: none while the reference is needed"}},
		{"slot := try", []string{"generation: valid in Arena epoch 0", "invalidation: ends the reference's validity at reset at 25:", "guarantee: every use reaches the live referent or panics with `InvalidReferenceGeneration`", "representation: an address, the location of the Arena's current epoch and the expected 64-bit epoch"}},
	}
	for _, test := range cases {
		idx := strings.Index(text, test.marker)
		if idx < 0 {
			t.Fatalf("marker %q missing", test.marker)
		}
		hover, ok := hoverForSource(uri, text, offsetPosition(text, idx))
		if !ok {
			t.Fatalf("%q: no hover", test.marker)
		}
		for _, want := range test.want {
			if !strings.Contains(hover.Contents.Value, want) {
				t.Errorf("%q: hover lacks %q", test.marker, want)
			}
		}
	}
}

// The hover names the reference category and its extent, and separates a length
// Sema knows from one that exists only at run time.
// Rules: rules/memory/reference_model.md — § 79(1)-(4); rules/tooling/lsp.md — "Hover".
func TestReferenceKindAndBoundsHover(t *testing.T) {
	text := `module main

fn Tail(values: ref int[]) ref int[] {
    return ref values[1..]
}

fn Count() uint {
    return 2
}

fn Main() int {
    let mut fixed := [1, 2, 3, 4]
    let n := Count()
    let part := ref fixed[1..<3]
    let a := part[0]
    let open := ref fixed[n..]
    let b := open[0]
    let whole := ref fixed
    let c := whole[0]
    let tail := Tail(ref fixed[..])
    let d := tail[0]
    let cell := ref mut fixed[2]
    *cell = 9
    return a + b + c + d
}
`
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for marker, wants := range map[string][]string{
		"part :=":  {"reference: shared (`ref`) slice", "bounds: 2 elements, `1..<3` of its source", "origin: `fixed`", "moving, freeing or replacing `fixed`"},
		"open :=":  {"reference: shared (`ref`) slice", "bounds: the length is known at run time", "the range is checked where the slice is created"},
		"whole :=": {"reference: shared (`ref`)\n", "bounds: 4 elements, fixed by the type"},
		"tail :=":  {"reference: shared (`ref`) slice", "bounds: the length is known at run time", "returned reference: `Tail`"},
		"cell :=":  {"reference: mutable (`ref mut`)", "bounds: one value"},
	} {
		hover, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, marker)))
		if !ok {
			t.Fatalf("%s: no hover", marker)
		}
		for _, want := range wants {
			if !strings.Contains(hover.Contents.Value, want) {
				t.Errorf("%s hover lacks %q:\n%s", marker, want, hover.Contents.Value)
			}
		}
	}
}

// Function hover presents the returned-reference origin summary with source
// parameter names.
// Rules: rules/memory/references.md — returned-reference summaries; rules/tooling/lsp.md — "Hover".
func TestReturnedReferenceSummaryHover(t *testing.T) {
	withDeepHover(t)
	text := `module main

type Pair struct {
    a: int,
    b: int,
}

fn First(pair: ref Pair) ref int {
    return ref pair.a
}

fn Pick(left: ref int, right: ref int, flag: bool) ref int {
    if flag {
        return left
    }
    return right
}

fn Main() int {
    let pair := Pair { a: 1, b: 2 }
    let other := 3
    return *First(ref pair) + *Pick(ref pair.b, ref other, true)
}
`
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for marker, want := range map[string]string{
		"fn First": "Returned reference: into `pair.a`",
		"fn Pick":  "Returned reference: into `left` or `right`",
	} {
		hover, _ := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, marker)+3))
		if !strings.Contains(hover.Contents.Value, want) {
			t.Errorf("%s hover lacks %q:\n%s", marker, want, hover.Contents.Value)
		}
	}
	hover, _ := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, "fn Main")+3))
	if strings.Contains(hover.Contents.Value, "Returned reference") {
		t.Errorf("non-reference function got a summary:\n%s", hover.Contents.Value)
	}
}
