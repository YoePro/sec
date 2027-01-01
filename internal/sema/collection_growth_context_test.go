package sema

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// collectionGrowthContextSource marks every line that must report S1293 on a
// target without an allocation context with "// S1293".
const collectionGrowthContextSource = `module main

fn Grow(values: ref mut list[int], users: ref mut map[int, int], names: ref mut set[int], text: string) Result[void, CollectionError] {
    try values.Append(1) // S1293
    let inserted := try values.Insert(0, 2) // S1293
    discard inserted
    let added := try names.Add(1) // S1293
    discard added
    let mut array: int[] := []
    try array.Append(3) // S1293
    try users.Reserve(4) // S1293
    let made := try map[int, int].WithCapacity(8) // S1293
    discard made
    let bytes := try text.ToByteArray() // S1293
    discard bytes
    let literal := {1, 2} // S1293
    discard literal
    return Ok()
}

fn Free(values: ref mut list[int], bounded: ref mut list[int, 4]) Result[void, CollectionError] {
    try values.Reserve(0)
    let empty := try set[int].WithCapacity(0)
    discard empty
    try bounded.Append(1)
    let mut array: int[] := []
    try array.Append(1..<1)
    let none: set[int] := {}
    discard none
    return Ok()
}

fn Push[T](value: T) Result[void, CollectionError] {
    let mut values: T[] := []
    try values.Append(<-value) // S1293
    return Ok()
}

fn Both() Result[void, CollectionError] {
    try Push(1)
    try Push("a")
    return Ok()
}
`

// S1293 lines of collectionGrowthContextSource.
func collectionGrowthContextLines() []int {
	var lines []int
	for i, line := range strings.Split(collectionGrowthContextSource, "\n") {
		if strings.HasSuffix(line, "// S1293") {
			lines = append(lines, i+1)
		}
	}
	return lines
}

// On a target profile whose allocation capabilities are unresolved
// (freestanding, rtos), every reachable allocating collection operation is a
// compile-time S1293 error, once per source site even when several generic
// specializations reach it: dynamic array, list and set growth, nonzero
// Reserve and WithCapacity, string array materialization and nonempty set
// literals. Requests proven empty, bounded collections and empty literals
// allocate nothing and are accepted, and a hosted target accepts all of them.
// The resolved noalloc profile keeps its root-graph policy: no declaration
// here is reached from a root, so only the set literal's own context error
// is reported.
// Rules: rules/memory/allocation.md — §§ 3(2a), 22; rules/collections/collections.md — §§ 13.12, 14.8, 15.5.
func TestCollectionGrowthRequiresAllocationContext(t *testing.T) {
	if errors := analyzeSourceRaw(t, collectionGrowthContextSource); len(errors) != 0 {
		t.Fatalf("hosted target: %v", errors)
	}
	for _, profile := range []string{"freestanding", "rtos", "", "noalloc"} {
		result := parser.New(lexer.NewWithFile(collectionGrowthContextSource, "growth.sec")).Parse()
		analyzer := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{TargetOS: "baremetal", TargetArch: "cortex-m3", Profile: profile, Allocation: layout.AssumedAllocation(profile), PointerWidthBits: 32})
		var lines []int
		for _, err := range analyzer.Analyze(result.Program) {
			if err.ID != diagnostics.CollectionGrowthWithoutAllocationContext {
				t.Errorf("%q: unexpected %s %s", profile, err.ID, err.Message)
				continue
			}
			if !strings.Contains(err.Message, "needs an allocation context") {
				t.Errorf("%q: message %s", profile, err.Message)
			}
			lines = append(lines, err.Line)
		}
		sort.Ints(lines)
		want := fmt.Sprint(collectionGrowthContextLines())
		if profile == "noalloc" {
			want = fmt.Sprint([]int{strings.Count(collectionGrowthContextSource[:strings.Index(collectionGrowthContextSource, "let literal")], "\n") + 1})
		}
		if got := fmt.Sprint(lines); got != want {
			t.Errorf("%q: S1293 on lines %s, want %s", profile, got, want)
		}
	}
}
