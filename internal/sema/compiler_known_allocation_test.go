package sema

import (
	"regexp"
	"sort"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// compilerKnownAllocationSource holds one @noAlloc function per compiler-known
// operation whose contract allocates, and Static with the forms that do not.
const compilerKnownAllocationSource = `module main

enum Color { Red, Green }

type Point struct { X: int, Y: int }

@noAlloc
fn SetUnion(a: set[int], b: set[int]) Result[set[int], CollectionError] {
    return Ok(try a.Union(b))
}

@noAlloc
fn SetDifference(a: set[int], b: set[int]) Result[set[int], CollectionError] {
    return Ok(try a.Difference(b))
}

@noAlloc
fn MapUpsert(m: ref mut map[int, int]) Result[void, CollectionError] {
    try m[1] = 2
    return Ok()
}

@noAlloc
fn FillArray(n: uint) Result[int[], CollectionError] {
    let values: int[] := try fill(0, n)
    return Ok(values)
}

@noAlloc
fn FillText(n: uint) Result[string, CollectionError] {
    let text: string := try fill("ab", n)
    return Ok(text)
}

@noAlloc
fn FloatText(f: float64) Result[string, StringError] {
    return Ok(try f.ToString())
}

@noAlloc
fn SizedText(n: int32) Result[string, StringError] {
    return Ok(try n.ToString())
}

@noAlloc
fn CharsText(c: char[2]) Result[string, StringError] {
    return Ok(try c.ToString())
}

@noAlloc
fn RunesText(r: rune[]) Result[string, StringError] {
    return Ok(try r.ToString())
}

@noAlloc
fn FixedBytesText(b: byte[4]) Result[string, StringError] {
    return Ok(try b.ToString())
}

@noAlloc
fn PointText(p: Point) Result[string, StringError] {
    return Ok(try p.ToString())
}

@noAlloc
fn EnumText(c: Color) Result[string, StringError] {
    return Ok(try c.ToString())
}

@noAlloc
fn ViewText(s: string) Result[string, StringError] {
    let view := s[0..1]
    return Ok(try view.ToString())
}

@noAlloc
fn Static(flag: bool, text: string, bytes: byte[], a: set[int, 4], b: set[int, 4], m: ref mut map[int, int, 4]) Result[void, CollectionError] {
    let shown := try flag.ToString() {
        Err(_) => "?"
    }
    let same := try text.ToString() {
        Err(_) => "?"
    }
    let summary := try bytes.ToString() {
        Err(_) => "?"
    }
    let empty: int[] := try fill(0, 0)
    let nothing: string := try fill("ab", 0)
    let both := try a.Union(b)
    discard shown
    discard same
    discard summary
    discard empty
    discard nothing
    discard both
    try m[1] = 2
    return Ok()
}
`

// Compiler-known operations whose contract allocates publish their
// allocation, so @noAlloc rejects them: dynamic set algebra (§ 15.3), a
// dynamic map upsert (§ 14.7), owning-array and string fill (§ 50(2)),
// materializing ToString on numbers, char/rune sequences, fixed byte arrays,
// aggregates and enums (§§ 56-62) and StringView.ToString (core-library.md
// § 5.8). Identity and static-text ToString (string, bool, the dynamic byte[]
// summary), zero-count fill and bounded set and map operations stay
// allocation-free. A ToString materializer needs an allocation context
// (S1098 where none exists) and, failing through its Result, never panics.
// Rules: rules/compiler/compiler_known_members.md — §§ 50, 52.1-62, 88;
// rules/collections/collections.md — §§ 14.7, 15.3; rules/memory/allocation.md — §§ 3(1), 24.
func TestCompilerKnownAllocatingMembers(t *testing.T) {
	want := []string{"CharsText", "FillArray", "FillText", "FloatText", "MapUpsert", "RunesText", "SetDifference", "SetUnion", "SizedText", "ViewText"}
	violation := regexp.MustCompile(`^function (\w+) does not satisfy @noAlloc`)
	var rejected []string
	for _, err := range analyzeSourceRaw(t, compilerKnownAllocationSource) {
		match := violation.FindStringSubmatch(err.Message)
		if match == nil {
			t.Fatalf("unexpected error: %s", err.Message)
		}
		rejected = append(rejected, match[1])
	}
	sort.Strings(rejected)
	if strings.Join(rejected, " ") != strings.Join(want, " ") {
		t.Fatalf("@noAlloc rejected %v, want %v", rejected, want)
	}

	plain := strings.ReplaceAll(compilerKnownAllocationSource, "@noAlloc\n", "")
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, plain)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	graph := analyzer.CallGraph()
	for _, name := range []string{"FloatText", "ViewText", "FillText"} {
		id := callGraphNodeIDByName(t, graph, name)
		for _, effect := range graph.EffectSummary(id).DirectEffects {
			if effect.Kind == EffectMayPanicStringMaterialization {
				t.Fatalf("%s: a Result-returning materializer may panic", name)
			}
		}
		known := false
		for _, fact := range analyzer.AllocationContextFacts() {
			known = known || fact.Callable == id && fact.Kind == ArenaEffectStringMaterialization && fact.ContextKnown && fact.Context.Available
		}
		if !known {
			t.Fatalf("%s: no string materialization with the hosted context", name)
		}
	}

	result := parser.New(lexer.NewWithFile(plain, "known.sec")).Parse()
	bare := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{TargetOS: "baremetal", TargetArch: "cortex-m3", Profile: "freestanding", Allocation: layout.AssumedAllocation("freestanding"), PointerWidthBits: 32})
	ids := map[string]int{}
	for _, err := range bare.Analyze(result.Program) {
		ids[err.ID]++
	}
	// Six text materializers (string fill and five ToString forms, S1098); the
	// type name of a struct or byte array and an enum member name are static.
	// and four growth sites (two set algebra calls, the upsert, array fill; S1293).
	if ids[diagnostics.StringMaterializationWithoutAllocationContext] != 6 || ids[diagnostics.CollectionGrowthWithoutAllocationContext] != 4 || len(ids) != 2 {
		t.Fatalf("freestanding diagnostics %v", ids)
	}
}
