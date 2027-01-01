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

// closureEnvironmentSource has one @noAlloc function per closure use; the
// names starting with Escape must be rejected, the others accepted.
const closureEnvironmentSource = `module main

type Holder struct {
    F: fn() int,
}

fn Named() int {
    return 1
}

@noAlloc
fn EscapeReturnBinding(o: int) fn() int {
    let f := capture(o) fn() int { return o }
    return f
}

@noAlloc
fn EscapeField(o: int, h: ref mut Holder) void {
    h.F = capture(o) fn() int { return o }
}

@noAlloc
fn EscapeStore(f: fn() int, h: ref mut Holder) void {
    h.F = f
}

@noAlloc
fn EscapeAggregate(o: int) Holder {
    let f := capture(o) fn() int { return o }
    return Holder{F: f}
}

@noAlloc
fn EscapeCollection(o: int, xs: ref mut list[fn() int]) Result[void, CollectionError] {
    try xs.Append(capture(o) fn() int { return o })
    return Ok()
}

@noAlloc
fn LocalUse(o: int) int {
    let f := capture(o) fn() int { return o }
    let mut h := Holder{F: f}
    h.F = capture(o) fn() int { return o + 1 }
    h.F = f
    return f()
}

@noAlloc
fn CaptureFree(h: ref mut Holder) fn() int {
    h.F = fn() int { return 2 }
    h.F = Named
    let g := fn() int { return 3 }
    return g
}

fn Run(f: fn() int) int {
    return f()
}

fn PassedToCall(o: int) int {
    return Run(capture(o) fn() int { return o })
}
`

// A callable value that may carry a capturing environment allocates where it
// escapes its frame: returned (directly, through a binding, or inside an
// aggregate), stored through a reference, or inserted into a collection
// reached through one. The effect sits at the escape point, so storing a
// parameter closure allocates in the storing function, and @noAlloc rejects
// exactly those functions. Local use and storage, a direct call, passing as
// an argument (the callee owns its own escapes) and capture-free values never
// allocate. A target with unresolved allocation capabilities reports S1293
// at each escape point.
// Rules: rules/declarations/lambda-functions.md — § 25 (owner decision 2026-12-08);
// rules/memory/allocation.md — § 18(2a); rules/analysis/closure_analysis.md — § 15(5a).
func TestClosureEnvironmentEscapeAllocates(t *testing.T) {
	violation := regexp.MustCompile(`^function (\w+) does not satisfy @noAlloc`)
	var rejected []string
	for _, err := range analyzeSourceRaw(t, closureEnvironmentSource) {
		match := violation.FindStringSubmatch(err.Message)
		if match == nil {
			t.Fatalf("unexpected error: %s", err.Message)
		}
		rejected = append(rejected, match[1])
	}
	sort.Strings(rejected)
	want := "EscapeAggregate EscapeCollection EscapeField EscapeReturnBinding EscapeStore"
	if got := strings.Join(rejected, " "); got != want {
		t.Fatalf("@noAlloc rejected %s, want %s", got, want)
	}

	plain := strings.ReplaceAll(closureEnvironmentSource, "@noAlloc\n", "")
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, plain)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	graph := analyzer.CallGraph()
	requirements := analyzer.AllocationContextRequirements()
	closureSites := func(name string) (CallableID, int) {
		id := callGraphNodeIDByName(t, graph, name)
		sites := 0
		for _, site := range graph.arenaEffects[id] {
			if site.Kind == ArenaEffectClosureEnvironment && site.MayAllocate {
				sites++
			}
		}
		return id, sites
	}
	for _, name := range strings.Fields(want) {
		id, sites := closureSites(name)
		if sites != 1 || requirements[id] != AllocationContextRequired {
			t.Fatalf("%s: %d closure-environment sites, context %s", name, sites, requirements[id])
		}
	}
	// Passing a capturing lambda as an argument is not an escape of the
	// caller's frame; Run's indirect call is the existing unknown-callee
	// effect, not an environment allocation.
	for _, name := range []string{"LocalUse", "CaptureFree", "Run", "PassedToCall"} {
		if _, sites := closureSites(name); sites != 0 {
			t.Fatalf("%s: %d closure-environment sites, want none", name, sites)
		}
	}

	result := parser.New(lexer.NewWithFile(plain, "closures.sec")).Parse()
	bare := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{TargetOS: "baremetal", TargetArch: "cortex-m3", Profile: "freestanding", Allocation: layout.AssumedAllocation("freestanding"), PointerWidthBits: 32})
	missing := 0
	for _, err := range bare.Analyze(result.Program) {
		if err.ID != diagnostics.CollectionGrowthWithoutAllocationContext {
			continue
		}
		missing++
		if !strings.Contains(err.Message, "closure environment") && !strings.Contains(err.Message, "collection growth") {
			t.Fatalf("message %s", err.Message)
		}
	}
	// One per escape point; the Append's growth shares its site.
	if missing != 5 {
		t.Fatalf("%d S1293 diagnostics, want 5", missing)
	}
}
